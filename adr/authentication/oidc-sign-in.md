# OIDC sign-in by ID-token exchange

An installation has exactly one sign-in method: password, or one OIDC identity provider (Entra ID, Google, Auth0, Keycloak, ...). In OIDC mode the SPA runs the authorization-code-with-PKCE flow itself and sends the provider's **ID token** to the API once, which validates it (issuer, audience = client ID, signature via discovery/JWKS, expiry) and issues launchbay's own access and refresh tokens. From then on the API only ever sees launchbay tokens, exactly as in password mode.

We do not validate provider access tokens on every request, as the Auth0 integration used to: Google's access tokens are opaque, Entra's are only validatable for a registered API scope, and each provider needed its own audience and claim configuration (Auth0 needed a custom Action just to put the email in the token). We also rejected a backend-driven code flow: it is the most robust shape, but every existing installation would have had to register a new callback URL and client secret with its provider, where the exchange keeps the SPA's existing redirect URI.

Nobody gets in by being known to the provider alone. A user must already exist in launchbay with an email; the first sign-in links an identity to them by an email the provider vouches for (`email_verified`, or an explicit per-installation trust setting for Entra, which does not send the claim). After that the identity is keyed on (issuer, subject).

## Consequences

- Only OIDC providers are supported; plain OAuth2 providers such as GitHub would need a different design.
- Only single-tenant Entra apps work, because the issuer is compared exactly.
- Disabling someone at the provider does not end their launchbay session until the launchbay refresh token expires (12h by default in OIDC mode); deleting the user in launchbay does so at once.
- Roles and groups are not read from the provider; authorization stays with launchbay's own role assignments (see `authorization.md`).

## Addendum: redeeming the code on the API, opt-in (2026-09)

Google has no single-page-application client type. Its *Web application* clients require `client_secret` at the token endpoint even with PKCE, and its *Desktop* clients only accept loopback redirect URIs. So a browser-only flow cannot sign in with Google.

When an installation sets `OIDC_CLIENT_SECRET`, the SPA still does the redirect and PKCE, with the same redirect URI (its origin). But instead of redeeming the code, it sends the code and the PKCE verifier to `POST /api/v1/auth/exchange-code`. The API redeems them with the secret and then validates the ID token and issues launchbay tokens exactly as the exchange does. It only redeems codes whose `redirect_uri` is the frontend's origin, so it cannot be used to redeem codes issued to other redirect URIs with its secret. `GET /auth/config` tells the frontend which mode is in use (`code_redemption`); the secret itself never leaves the API.

It is opt-in rather than the only flow because Entra ID codes issued to a *Single-page application* registration can only be redeemed by the browser, cross-origin. Redeeming them server-side fails with `AADSTS9002327`. Always redeeming on the API would bring back the migration cost this ADR rejected: every Entra installation re-registering as a *Web* app with a secret. Shipping the secret in the frontend bundle was rejected too, since Google treats a *Web application* client's secret as confidential.

## Addendum: password sign-in is for development only (2026-11)

Any installation people actually use signs in with OIDC. The `password` sign-in method exists for local development and tests: it is the default in `hacking/`, one of the preview environment's sign-in profiles, and what e2e runs use. The seeder is the only thing that creates password users.

So password sign-in gets nothing beyond what those setups need. There is no inviting people, setting or resetting passwords, password policy or self-service, in the API or the UI. Features that let people in are designed for OIDC only. In password mode they may simply be missing, as long as the seeded users keep working. This drops the password management `implementation-plan.md` planned (admin resets, minimum lengths, migrations that set passwords).

We kept password mode instead of running a local identity provider in every development setup. A development installation then needs no provider registration, and the seeder can create users who can sign in right away.
