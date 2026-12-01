# Sign-in

How people sign in to a LaunchBay installation, and how to set it up with Microsoft Entra ID, Google or Auth0. Machines never use any of this: satellites and the CLI authenticate with API keys.

Connecting Claude or another MCP client goes through this same sign-in, followed by a consent screen. See [mcp.md](mcp.md).

Sign-in is configured on the API only. The frontend asks the API at startup (`GET /api/v1/auth/config`) and needs nothing but `BACKEND_URL`.

## Sign-in methods

An installation has exactly one sign-in method:

- **`password`**: username and password, checked by the API itself. **For local development and tests only.** The seeder creates password users, and it is the default in `hacking/`. There is no way to invite people or set passwords, so a production installation uses `oidc`.
- **`oidc`**: people sign in at one **identity provider** (any OpenID Connect provider with discovery: Entra ID, Google, Auth0, Keycloak, ...). The frontend runs the authorization-code flow with PKCE, and the API exchanges the provider's ID token once for LaunchBay's own tokens. See `adr/authentication/oidc-sign-in.md` for why.

In `oidc` mode `POST /api/v1/auth/login` is refused. In `password` mode the ID-token exchange (`POST /api/v1/auth/exchange`) and the code exchange (`POST /api/v1/auth/exchange-code`) are refused.

### Who redeems the authorization code

- **The browser (default):** the frontend redeems the code at the provider's token endpoint itself, as a public client, and sends the API the ID token. This is what Entra ID's *Single-page application* registrations, Auth0 and Keycloak expect.
- **The API, when `OIDC_CLIENT_SECRET` is set:** the frontend sends the API the code and its PKCE verifier instead. The API redeems them with the client secret, then signs the person in the same way. This is for providers whose token endpoint requires a secret, such as Google. The secret stays on the API: it is never logged, returned by any endpoint or sent to the browser.

The API only redeems codes issued for the frontend's origin, taken from `FRONTEND_BASE_URL`.

The API picks the method from `SIGN_IN_METHOD`. When that is unset, it is `oidc` if `OIDC_ISSUER` is set (or the deprecated `AUTH0_ENABLED=true`), and `password` otherwise. It logs what it chose at startup:

```
INF Sign-in configured method=oidc issuer=https://login.microsoftonline.com/<tenant-id>/v2.0 code_redemption=browser refresh_token_lifetime=12h0m0s
```

## Settings

All on the API.

| Variable | Default | Meaning |
|---|---|---|
| `SIGN_IN_METHOD` | inferred, see above | `password` or `oidc` |
| `OIDC_ISSUER` | | The identity provider's issuer URL, exactly as its discovery document states it (trailing slash included, if it has one). Keys are found through discovery. |
| `OIDC_CLIENT_ID` | | The client ID of the application you register at the identity provider. ID tokens must be issued to it. |
| `OIDC_CLIENT_SECRET` | | Only for providers that require one at the token endpoint, such as Google. Makes the API redeem authorization codes; see [above](#who-redeems-the-authorization-code). Read it from a Kubernetes Secret, not a literal in the Deployment. |
| `FRONTEND_BASE_URL` | `http://localhost:5173` | Where the frontend is served. With `OIDC_CLIENT_SECRET`, its origin is the only redirect URI the API redeems codes for, and the API refuses to start if it is not an absolute `http` or `https` URL. |
| `OIDC_TRUST_UNVERIFIED_EMAIL` | `false` | Link by an email the identity provider does not mark as verified. See [Who gets in](#who-gets-in). |
| `JWT_REFRESH_EXPIRATION` | `43200` (12 hours) in `oidc`, `604800` (7 days) in `password` | Seconds. How long a session lasts without the person signing in again. |
| `JWT_ACCESS_EXPIRATION` | `3600` (1 hour) | Seconds. |

In `oidc` mode the API refuses to start without `OIDC_ISSUER` and `OIDC_CLIENT_ID`.

What to register at any identity provider:

- **Application type:** a single-page application / public client using the authorization code flow with PKCE, with no client secret. Only if the provider has no such type, as with Google, a confidential (web) client whose secret you set as `OIDC_CLIENT_SECRET`.
- **Redirect URI:** the frontend's origin, e.g. `https://launchbay.example.com`, with no path. The same URL is used after sign-out.
- **Scopes requested:** `openid email profile`.

## Who gets in

Nobody gets in just by being known to the identity provider. A person can sign in only if a LaunchBay user with their email already exists. This is what inviting someone means.

- **First sign-in (linking):** the API links the identity to the user whose email matches the ID token's `email`, ignoring case. This only happens when the token's `email_verified` is `true`, or when the claim is absent and `OIDC_TRUST_UNVERIFIED_EMAIL=true`. An explicit `email_verified: false` never links.
- **After that:** the person is recognised by their subject at the issuer. Changing their email at the provider does not matter.
- **Refused:** when no user has the email, the email is not verified, or the provider sent no email, the person sees "You have not been invited to this installation" with the email they signed in as, the API's reason, and a sign-out button. The frontend does not send them back to the identity provider on its own.

To invite someone, create a user with their email:

- in the frontend: **Administration → Users → New User**, filling in **Email**; or
- through the API: `POST /api/v1/organizations/{org_id}/users` with `{"name": "...", "username": "...", "email": "..."}`.

Deleting the user ends their session at the next token refresh (within `JWT_ACCESS_EXPIRATION`). Disabling them only at the identity provider takes effect when their LaunchBay session expires (`JWT_REFRESH_EXPIRATION`).

### The first user

A new installation has no users to invite anyone with. Create the organization and its first user with the `init` command. It ships in the API image as `/usr/local/bin/init`; from a checkout, run `go run ./cmd/init` in `backend/`. It needs the same database settings as the API, and migrates the database itself, so the API does not have to have run first:

```
init --org-name acme --user-name "Alice Example" --email alice@example.com
```

The user has no identity yet; their first sign-in links one. `--username` defaults to the email.

## Microsoft Entra ID

Only single-tenant applications work: the issuer is compared exactly, and a multi-tenant app's tokens carry each user's own tenant in the issuer.

1. In the Entra admin center, go to **App registrations → New registration**.
   - **Supported account types:** *Accounts in this organizational directory only*.
   - **Redirect URI:** platform *Single-page application*, URL = your frontend origin.
2. On the app's **Overview** page, note the *Application (client) ID* and the *Directory (tenant) ID*.
3. Under **Token configuration → Add optional claim**, choose token type *ID* and add `email`, to make sure the ID token carries it. Users without an email address in Entra cannot be linked.
4. Configure the API:

   ```
   OIDC_ISSUER=https://login.microsoftonline.com/<directory-tenant-id>/v2.0
   OIDC_CLIENT_ID=<application-client-id>
   OIDC_TRUST_UNVERIFIED_EMAIL=true
   ```

`OIDC_TRUST_UNVERIFIED_EMAIL=true` is needed because Entra never sends `email_verified`. With it, the API takes the `email` in a token from your tenant as belonging to the person signing in.
- **Member accounts:** their email addresses are set by your tenant's administrators, so trusting them is sound.
- **Guest (B2B) accounts:** their addresses come from outside your tenant. If your tenant has guests, only invite them to LaunchBay under an address you have confirmed is theirs.

Sign-out also ends the Entra session, because Entra advertises an `end_session_endpoint`.

## Google

1. In the Google Cloud console, open **Google Auth Platform** (formerly **APIs & Services → OAuth consent screen**) and set it up. Under **Audience**:
   - *Internal* limits sign-in to your Google Workspace.
   - *External* lets any Google account authenticate. Access is still invite-only: an account whose email no LaunchBay user has is refused.
2. Under **Clients** (formerly **Credentials → Create credentials → OAuth client ID**), create a client of type *Web application*.
   - **Authorized JavaScript origins:** your frontend origin.
   - **Authorized redirect URIs:** your frontend origin.
3. Note the client's *Client ID* and *Client secret*.
4. Configure the API:

   ```
   OIDC_ISSUER=https://accounts.google.com
   OIDC_CLIENT_ID=<client-id>.apps.googleusercontent.com
   OIDC_CLIENT_SECRET=<client-secret>
   FRONTEND_BASE_URL=<your frontend origin>
   ```

   Keep the secret in a Kubernetes Secret and reference it from the API's Deployment, as `hacking/k8s/api/deployment.yaml` does:

   ```yaml
   - name: OIDC_CLIENT_SECRET
     valueFrom:
       secretKeyRef: {name: launchbay-oidc, key: client-secret}
   ```

Google has no single-page application client type. Its *Web application* clients require the client secret at the token endpoint even with PKCE, so with Google the API redeems the code (see [Who redeems the authorization code](#who-redeems-the-authorization-code)). Without `OIDC_CLIENT_SECRET`, sign-in fails at the token request with `client_secret is missing`.

Google sends `email_verified`, so no trust setting is needed.

Google has no `end_session_endpoint`, so signing out of LaunchBay does not sign you out of Google.

## Auth0

1. In the Auth0 dashboard, go to **Applications → Create Application** and choose *Single Page Web Applications*.
2. In the application's settings, set each of these to your frontend origin:
   - *Allowed Callback URLs*
   - *Allowed Logout URLs*
   - *Allowed Web Origins*
3. Configure the API:

   ```
   OIDC_ISSUER=https://<tenant>.<region>.auth0.com/
   OIDC_CLIENT_ID=<client-id>
   ```

   Keep the trailing slash: Auth0's issuer has one, and it is compared exactly. Some tenants have no region in their domain, and a custom domain changes the issuer. When in doubt, copy `issuer` from `https://<your-auth0-domain>/.well-known/openid-configuration`.

Auth0 sends `email_verified`, so no trust setting is needed.

Sign-out also ends the Auth0 session only when the tenant advertises an `end_session_endpoint`. That requires turning on **Settings → Advanced → RP-Initiated Logout End Session Endpoint Discovery** for the tenant. Otherwise signing out only ends the LaunchBay session.

## Upgrading an existing Auth0 installation

Installations from before OIDC sign-in used Auth0 access tokens and `AUTH0_*` variables. They keep working after an upgrade with **one change: copy the frontend's `AUTH0_CLIENT_ID` to the API.** No Auth0 dashboard change is needed: the redirect and logout URLs stay the same.

Without the client ID, the API refuses to start:

```
ERR invalid sign-in configuration error="sign-in method is oidc but OIDC_CLIENT_ID is not set. If you are upgrading an Auth0 installation, copy the frontend's AUTH0_CLIENT_ID to the API"
```

With it, the old variables still work, but each one logs a warning at startup:

```
WRN AUTH0_ISSUER is deprecated; use OIDC_ISSUER
WRN AUTH0_CLIENT_ID is deprecated; use OIDC_CLIENT_ID
WRN AUTH0_ENABLED is deprecated; use SIGN_IN_METHOD=oidc
WRN AUTH0_JWKS_URL is ignored; keys are found through the issuer's discovery document
WRN AUTH0_AUDIENCE is ignored; ID tokens are checked against the client ID
```

Rename them at your convenience:
- `AUTH0_ISSUER` → `OIDC_ISSUER`
- `AUTH0_CLIENT_ID` → `OIDC_CLIENT_ID`
- `AUTH0_ENABLED=true` → `SIGN_IN_METHOD=oidc`, or just drop it, since `OIDC_ISSUER` implies it
- remove `AUTH0_JWKS_URL` and `AUTH0_AUDIENCE`

If both an old and a new name are set, the new one wins and the old one is reported as ignored, e.g. `AUTH0_ISSUER is ignored because OIDC_ISSUER is set`. On an installation whose sign-in method is `password`, a leftover `AUTH0_ISSUER` or `AUTH0_CLIENT_ID` is reported as ignored instead: renaming it would switch the installation to `oidc`.

What else changes:

- **Existing users stay linked.** At startup the API adopts the identities the old integration stored as identities at the configured issuer, so nobody is asked to link again. If two identities would end up the same (the same Auth0 user in two Auth0 organizations, linked to two LaunchBay users), the API refuses to start and names them:

  ```
  ERR failed to adopt Auth0 identities error="cannot adopt Auth0 identities as identities at https://<tenant>.<region>.auth0.com/: several identities would have the same subject. Delete all but one of each and restart:\n  subject auth0|abc: identity <id> of user <id> (<username>), identity <id> of user <id> (<username>)"
  ```

  Each `\n` starts another subject. Delete all but one of each group from `user_identities`, then restart.
- **Users have an email now.** Usernames that were email addresses were copied into the new email field during the upgrade. When you add people from now on, fill in their **Email**, or they cannot sign in.
- **Sessions last 12 hours by default** instead of 7 days. Set `JWT_REFRESH_EXPIRATION=604800` to keep 7 days.
- **The frontend container reads only `BACKEND_URL`.** Remove its `AUTH0_*` variables.
- **The Auth0 Post-Login Action that added `launchbay/email` to access tokens is no longer used**, and neither is the Auth0 API (audience) the frontend requested. You can delete both.
- **`cmd/init`:** `--provider-user-id` is gone. Use `--email`.

## Changing identity provider

Identities are keyed on the issuer. After you point `OIDC_ISSUER` at a different provider, each person is linked again by email on their first sign-in there. Their old identities stay in the database, unused.
