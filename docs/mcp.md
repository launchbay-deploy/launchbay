# Connecting Claude (MCP)

How to let people use LaunchBay from Claude Desktop, claude.ai and Claude Code, or any other MCP client, as their own LaunchBay user.

LaunchBay serves an MCP server from the API at `/mcp`, and is itself the OAuth authorization server those clients use to get access to it. Someone adds the MCP URL to their client, the client opens a browser, they sign in with the installation's usual [sign-in method](sign-in.md), and approve the client on LaunchBay's consent screen. See `adr/authentication/mcp-oauth.md` for why it works this way, and the Sign-in section of `backend/CONTEXT.md` for the terms used here (**connected app**, **grant**, **scope**).

## Turning it on

It is off by default. All settings are on the API:

| Variable | Default | Meaning |
|---|---|---|
| `MCP_ENABLED` | `false` | Serve `/mcp` and the OAuth endpoints clients need (`/.well-known/oauth-protected-resource`, `/.well-known/oauth-authorization-server`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`). Without it none of these routes exist. |
| `API_PUBLIC_URL` | | The API's base URL **exactly as clients reach it**, such as `https://launchbay-api.example.com`. No path. Required when `MCP_ENABLED` is set; the API refuses to start without it. |
| `FRONTEND_BASE_URL` | `http://localhost:5173` | Where the frontend is. `/oauth/authorize` sends the browser to the consent screen at `FRONTEND_BASE_URL/oauth/consent`. |

`API_PUBLIC_URL` is not just a label. It is the OAuth issuer, the MCP server's resource URL (`API_PUBLIC_URL/mcp`) and the audience of every token a client gets. Clients check that the URLs in the metadata match the one they connected to, so if it differs from the address people type in their client (a different host, `http` instead of `https`, an internal name behind a proxy), connecting fails. Behind a reverse proxy or ingress, use the public address, not the one the API listens on.

`API_PUBLIC_URL` must be a bare origin (`https://launchbay-api.example.com`), with no path. Publishing the API under a path prefix such as `https://example.com/launchbay-api` is not supported.

The MCP server and its OAuth endpoints are at the root of the API's host, not under `/api/v1`: `/mcp`, `/oauth/*` and `/.well-known/*`. If the whole host is sent to the API (as in `hacking/`), there is nothing to do. If a reverse proxy or ingress only forwards some paths to the API, for example only `/api/*` because the frontend shares the host, forward these three as well.

The frontend needs no configuration.

### Where the API has to be reachable from

The client talks to the API itself; the browser only takes the person through sign-in and consent. So the API must be reachable **from wherever the client runs**:

- **Claude Code** runs on your machine. A LaunchBay API on `localhost` or on your internal network works.
- **claude.ai** connects to MCP servers from Anthropic's cloud, not from your browser. The API must be reachable from the internet at `API_PUBLIC_URL`; a `localhost` or internal-only API will not work there.
- **Claude Desktop**: custom connectors added under **Settings → Connectors** are connected the same way as in claude.ai, from Anthropic's cloud, so they need a publicly reachable API too. To try a local API from your own machine, use Claude Code.

## Connecting a client

The URL to add is always `API_PUBLIC_URL` followed by `/mcp`, e.g. `https://launchbay-api.example.com/mcp`. No client ID, secret or token has to be entered: the client registers itself as a connected app the first time.

### claude.ai and Claude Desktop

1. Open **Settings → Connectors** and choose **Add custom connector**.
2. Give it a name, such as *LaunchBay*, and set the URL to `API_PUBLIC_URL/mcp`. Leave the advanced OAuth settings empty.
3. Choose **Connect**. A browser window opens on LaunchBay: sign in if you are not already, then approve on the consent screen.

On Team and Enterprise plans an owner may have to add the connector for the organization first.

### Claude Code

```
claude mcp add --transport http launchbay https://launchbay-api.example.com/mcp
```

Then run `/mcp` inside Claude Code, pick `launchbay` and choose **Authenticate**. Claude Code opens your browser for sign-in and consent, and receives the result on a local port.

## The consent screen

After signing in, the person sees which **connected app** is asking (the name the client registered with, such as *Claude* or *Claude Code*), and the **organization** it will act in, which is always their own. They choose its **scopes**:

- **`read`** is always included: look at applications, deploy targets, deploys and their logs.
- **`deploy`** is off by default: start and cancel deploys.
- **`configure`** is off by default: create, change and delete applications (their deployment rules included), dimension groups, step sequences, step types and target variables, and reassign applications to other dimension groups.

`deploy` and `configure` can only be ticked when the client asked for them; otherwise they are shown as not requested.

**Approve** creates a grant with those scopes and sends the browser back to the client, which finishes connecting on its own. **Deny** sends the browser back with an `access_denied` error, and the client gets nothing.

Some things to know:

- Anything a connected app does is done as that person, through their grant, and is only ever what that person could do. Deploys through it go through the same deployment requirements and approvals as any other.
- Approving the same connected app again replaces the earlier grant instead of adding a second one. That is also how to change its scopes: connect again.
- A consent link lasts 10 minutes and can be decided once. An expired, already used or unknown link shows an error and sends the browser nowhere; start connecting again from the client.
- Sign-in is the installation's normal one. With OIDC, someone the identity provider knows but LaunchBay does not is refused exactly as they are when signing in to the frontend.
- A grant ends when it is revoked, when it goes unused for 30 days, or when the user is deleted in LaunchBay. Disabling someone only at the identity provider does not end their grants. See below.

## Tools

Every tool acts as the person who connected, in their organization; anything in another organization is reported as not found. Tools are listed to every connected app, and a call without the scope it needs fails with an error naming that scope. Terms are those of `backend/CONTEXT.md`: **deploy target**, **valid combination**, **invalid combination**, **latest version**, **available upgrade**.

Applications are given by ID or by exact name (matched ignoring case when no name matches exactly; a name used in several application groups needs the ID). Deploys are given by ID. Output is JSON with names next to IDs. Secret values never appear: deploys show no variables, and logs are already masked.

### `read` scope

All read tools are annotated `readOnlyHint: true`.

| Tool | Input | Returns |
|---|---|---|
| `list_applications` | none | Every application with its ID and application group. |
| `get_application` | `application` | The application's `etag` (of its settings, the value `GET .../applications/{id}` returns in its `ETag` header without the quotes), `version_requirements`, `deployment_requirements`, `allow_forced_deploys`, `shading_key` (the version metadata key the release tree shades versions by, absent for no shading) `linkage_key` (the version metadata key whose equal values mark two versions as the same build, which the release tree links, absent for no linkage) and `info_url_key` (the version metadata key whose http or https value has more about a version, absent for none); its ordering rule, latest version, the 20 most recently created published versions and their count, and for every valid combination the live version, the newest available upgrade (and how many there are), any deploy in progress and, when a [rollout has it locked](rollouts.md#locked-deploy-targets), `locked_by_rollout`, and when [deploy freezes](deployment-requirements.md#deploy-freezes) cover it, their IDs in `frozen_by`. `deploy_freezes` lists the application's freezes. Invalid combinations are not part of what is live; they are only listed under `invalid_combinations`. |
| `get_version` | `application`, `version` (its ID or exact version string) | One version, with the same fields `GET .../versions/{version_id}` returns: its ID, version string, whether it is a draft, when it was created and its `metadata`, along with its application. Any version can be read, drafts included, not only the 20 `get_application` lists. Surrounding spaces are ignored; an unknown version is an error naming the application's most recent versions, as with `create_deploy` and `create_rollout`. |
| `list_deploy_targets` | `application`, optional `deploy_target` (some dimension values) | The application's dimensions, the values each can take, and its valid combinations as dimension→value maps, narrowed to those with every given value. Values and combinations come in the order the dimension group declares its values (such as dev, staging, prod), which is the order to give `create_rollout` unless the person gives another. An unknown dimension is an error naming the real ones. |
| `list_deploys` | optional `application`, `deploy_target` (all or some dimension values), `status` (list), `started_after` (inclusive), `started_before` (exclusive), `limit`, `offset` | The organization's matching deploys, newest first: ID, application, version, status, deploy target, start and finish, who started it. `limit` defaults to 20 and is capped at 100; `has_more` and `next_offset` page through the rest. Times are RFC 3339 or a date. |
| `get_deploy` | `deploy_id` | Status, application, version, deploy target, `target_variables` (the target variable values the deploy ran with, by name; `{}` when it has none, and a variable with no value for the deploy target is absent), who started it, every step in run order with its status and error, `failing_step` (the first step that failed, with its error) and a one-line `summary`. |
| `get_deploy_logs` | `deploy_id`, optional `step` (ID or name), optional `tail` | The last `tail` lines (default 200, max 1000), oldest first, each prefixed with its time and, for the whole deploy, its step; whether earlier lines were cut. Running deploys return their output so far. |
| `list_rollouts` | `application`, optional `limit`, `offset` | The application's [rollouts](rollouts.md), newest first: ID, version, mode, status, how many deploy targets, when created and finished, who started it. |
| `get_rollout` | `application`, `rollout_id` | One rollout with every deploy target in its order and what has become of it: `waiting`, `started` (with its deploy's ID and status), `refused` (with the reason) or `not_reached`; and `ended_reason` for one that did not succeed. |
| `get_skill` | none | The launchbay skill (see [below](#the-launchbay-skill)): `name` (`launchbay`), `version` (the installation's) and `files`, each a `path` relative to the skill's directory and its `content`. `SKILL.md`'s frontmatter records the version as `metadata.launchbay-version`. |
| `get_step_sequence` | `application` | The application's step sequence (`step_sequence`, the StepSequence/v1 document; `{}` when it has none) and its `etag`: the value `GET .../step-sequence-definition` returns in its `ETag` header, without the quotes. |
| `list_dimension_groups` | none | Every dimension group in the organization: `id`, `name`, `description` and `etag`. |
| `get_dimension_group` | `dimension_group` (ID or name) | One dimension group with its `config` (dimensions, types, values, rules) and `etag`, the value `GET .../dimension-groups/{id}` returns in its `ETag` header without the quotes. |
| `preview_reassign_dimension_group` | `application`, `dimension_group` | What putting the application on the dimension group would strand, exactly as `GET .../reassign-preview` reports it: invalid combinations and the live versions on them, deployment rules, deploy freezes, target variable entries and step sequence reads naming what the group does not declare, and deploys that have not finished. |
| `get_target_variables` | `application` | The application's target variables (each `name` and its `entries`: `dimensions`, `priority`, and a literal `value` or the name of a `secret`) and their `etag`, the value `GET .../target-variables` returns in its `ETag` header without the quotes. A secret's value never appears. |
| `preview_target_variables` | `application`, `variables` | What an unsaved document gives every valid combination, and the problems a save would refuse, exactly as `POST .../target-variables/preview` resolves it. |
| `list_step_types` | none | Every registered step type version in the organization: `id`, `name`, `version`, `type` (RunDockerContainerV1, RunKubernetesPodV1 or RunArgoWorkflowV1) and `etag`. The built-in `stdlib.*` types are not listed. |
| `get_step_type` | `step_type` (ID or name), optional `version` (needed when the name has several) | One step type version with its `entry_spec` (`inputDefinition` and `spec`, as REST returns `entrySpec`) and `etag`. A name with several versions and no `version` is an error listing them. |
| `get_guide` | `topic` | One reference guide as Markdown (`content`), with the `topic` and the installation's current `version`. The topics are `step-sequences` ([step sequences](step-sequences.md)), `step-types` ([step types](step-types.md)), `deployment-requirements` ([deployment requirements](deployment-requirements.md)), `dimension-groups` ([dimension groups](dimension-groups.md)) and `target-variables` ([target variables](target-variables.md)). An unknown topic is an error listing the topics there are. |

`list_deploys` and `get_deploy` also give `connected_app` for a deploy started through one, and `rollout`, the ID of the [rollout](rollouts.md) that made the deploy, for one a rollout made.

### `deploy` scope

These tools change what runs where. They are annotated `readOnlyHint: false` and `destructiveHint: true`, so clients ask the person before calling them. With a `read`-only grant they are still listed, and calling one fails with an error naming the `deploy` scope; nothing changes. To add the scope, connect the app again and tick **deploy**.

| Tool | Input | Does |
|---|---|---|
| `create_deploy` | `application`, `version` (version string such as `1.4.0`, or ID), `deploy_target` (a value for every dimension), optional `force` (`reason`; only on an application that allows forced deploys, see [deployment requirements](deployment-requirements.md#forced-deploys)) | Starts a deploy as the person, exactly as **Deploy** in the UI or `POST .../deploys` does, and returns it: ID, status, version, deploy target, who started it and the connected app. |
| `cancel_deploy` | `deploy_id`, optional `mode` (`soft`, the default, or `hard`) | Cancels a pending or running deploy in the person's organization, exactly as **Cancel** in the UI does. `soft` lets the running step finish and leaves the deploy `cancelling` until it stops; `hard` stops every step at once. A finished deploy cannot be cancelled, and another organization's deploy is not found. |
| `create_rollout` | `application`, `version`, `deploy_targets` (at least two full deploy targets, in the order the rollout takes them), `mode` (`one_at_a_time` or `all_at_once`), optional `on_failure` (`stop` or `continue`) and `force` | Starts a [rollout](rollouts.md) as the person, exactly as `POST .../rollouts` does, and returns it with its deploy targets and the deploy created for each. Refused whole, with nothing deployed, when any target would be refused a deploy. |
| `stop_rollout` | `application`, `rollout_id` | Tells a one-at-a-time [rollout](rollouts.md#stopping-one) to start no more deploys, exactly as `POST .../rollouts/{rollout_id}/stop` does. The deploy under way is not cancelled. |

`create_deploy` only deploys to a full deploy target that is a valid combination. Nothing is deployed when:

- the target leaves out a dimension but matches valid combinations: the error lists them (up to 20) so the model can ask which one was meant;
- the target is not a valid combination, or has a value no valid combination has: the error gives the values each dimension can take;
- the target names a dimension the application does not have, or the version is not one of the application's (the error names its most recent versions).

**No shortcuts.** A deploy through MCP goes through the same service call as one from the UI or the REST API. The application's deployment requirements apply unchanged (a pre-release version is refused for a target whose rule allows only releases, with the same message), and a deploy already in progress to the same target blocks a new one, as does a [rollout that has the target locked](rollouts.md#locked-deploy-targets).

**Recorded as through the connected app.** The deploy's `created_by` is the person, and its `connected_app` (`id`, `name`) is the app they went through. The deploy history and deploy page show it as *@alice via Claude*. Deploys made in the UI, with the REST API or with an API key have no `connected_app`. If the connected app is later deleted, its deploys stay and no longer name it.

### `configure` scope

These tools change an application's configuration, exactly as its page in launchbay or the REST API does: the same validation, the same limits, and nothing more. They are annotated `readOnlyHint: false` and `destructiveHint: true`, so clients ask the person before calling them. With a grant without `configure` they are still listed, and calling one fails with an error naming the `configure` scope; nothing changes. To add the scope, connect the app again and tick **configure**.

Like the REST writes they mirror, those that change or delete something take the version they replace, and all of them can be dry-run (see `adr/optimistic-concurrency/if-match.md`). Their bodies are checked against the same request schema REST uses, so a document REST refuses with `422` is refused here with the same reason.

- **`etag`** is required. It is the `etag` the matching read tool returned, which REST takes as `If-Match`. When someone has changed the resource since, in the UI or anywhere else, the write is refused and the error says to read it again and reapply the change. Nothing is overwritten unseen.
- **`dry_run`** runs the whole write, every check included, and saves nothing. It fails exactly when the real write would. Its result's `etag` is the one sent, since nothing changed. (REST's dry run answers with the `ETag` the proposed document would have; MCP returns the one to save with, which is what a model needs next.)

| Tool | Input | Does |
|---|---|---|
| `create_application` | `application_group` (ID or name), `name`, `dimension_group` (ID or name), optional `version_requirements`, `deployment_requirements`, `allow_forced_deploys`, `shading_key`, `linkage_key`, `info_url_key`, `dry_run` | Creates an application, exactly as the **Applications** page or `POST .../applications` does, and returns it with its `etag`. `shading_key` names the version metadata key the release tree shades versions by: one of the keys `version_requirements` declares, optional ones included; no shading when left out. `linkage_key` names the version metadata key whose equal values mark two versions as the same build, under the same rule; no linkage when left out. `info_url_key` names the version metadata key whose http or https value has more about a version, such as its pull request; it is free text, need not be a declared key, and is none when left out. A name its application group already has, ignoring case, is refused. A dry run returns no `id` or `etag`. |
| `update_application` | `application`, optional `name`, `version_requirements`, `deployment_requirements`, `allow_forced_deploys`, `shading_key`, `linkage_key`, `info_url_key`, `etag`, optional `dry_run` | Changes an application's settings, exactly as its **Settings** page or `PUT .../applications/{id}` does: each one given replaces the stored one whole, and those left out are kept. To change one deployment rule, send every deployment rule. An empty `shading_key` turns shading off and an empty `linkage_key` turns linkage off and an empty `info_url_key` turns info URLs off; version requirements that stop declaring either key are refused unless the same call changes that key too. The application's step sequence and target variables are not its settings and are not touched. |
| `delete_application` | `application`, `etag`, optional `dry_run` | Deletes an application, exactly as `DELETE .../applications/{id}` does, and everything it owns with it: its versions and their artifacts, its deploys with their steps and logs, what is live where, its open values, step sequence and target variables, and its secrets with the values launchbay stored for them. Refused while a deploy of it has not finished. |
| `create_deploy_freeze` | `application`, optional `dimensions` (values per dimension; none freezes every deploy target), `reason` | Creates a [deploy freeze](deployment-requirements.md#deploy-freezes), exactly as the **Settings** page or `POST .../deploy-freezes` does: every deploy to a deploy target it covers is refused, forced or not, until it is lifted. Takes no `etag` or `dry_run`, since it replaces nothing. |
| `lift_deploy_freeze` | `application`, `deploy_freeze_id` (from `get_application`) | Lifts one, exactly as `DELETE .../deploy-freezes/{id}` does. Its description tells the model to do so only when the person asks, never to get a refused deploy through. Takes no `etag` or `dry_run`: a freeze is never edited. |
| `create_dimension_group` | `name`, `description` (may be empty), `config`, optional `dry_run` | Creates a dimension group, exactly as the **Dimensions** page or `POST .../dimension-groups` does, and returns it with its `etag`. A dry run returns no `id` or `etag`. |
| `update_dimension_group` | `dimension_group`, optional `name`, `description`, `config` (whole, replacing the stored one), `etag`, optional `dry_run` | Changes a dimension group, exactly as `PUT .../dimension-groups/{id}` does. Every application on it gets the new deploy targets: one it no longer permits becomes an invalid combination. A refused type change lists everything in its way. |
| `delete_dimension_group` | `dimension_group`, `etag`, optional `dry_run` | Deletes a dimension group no application is on, exactly as `DELETE .../dimension-groups/{id}` does. One that applications are on is refused, naming them. |
| `reassign_dimension_group` | `application`, `dimension_group`, `etag` (the application's, from `get_application`), optional `dry_run` | Puts the application on the dimension group, exactly as `POST .../reassign-dimension-group` does, and returns the application with its new `etag`. Only the pointer changes; refused while a deploy of the application has not finished. |
| `save_target_variables` | `application`, `variables` (the whole document), `etag`, optional `dry_run` | Replaces the application's target variables, exactly as its **Variables** page or `PUT .../target-variables` does: a variable left out is removed. A secret entry names a secret the application can see; secrets cannot be created or set here. |
| `register_step_type` | `name`, `version`, `type`, `entry_spec`, optional `dry_run` | Registers a step type version, exactly as the **Step Types** page or `POST .../step-type-registry` does, and returns it with its `etag`. A name and version that exist are refused. Not annotated destructive, since it adds rather than changes. Its description warns that a second version of a name currently makes every step sequence using that name fail to save or deploy (see [step types](step-types.md#several-versions-of-one-name-break-every-step-sequence-using-it)). A dry run returns no `id` or `etag`, since nothing was stored. |
| `update_step_type` | `step_type`, optional `version`, `entry_spec` (the whole `inputDefinition` and `spec`), `etag`, optional `dry_run` | Replaces one version's `inputDefinition` and `spec` in place, exactly as its page or `PUT .../step-type-registry/{id}` does. Every step sequence using that version runs the new definition from then on. |
| `delete_step_type` | `step_type`, optional `version`, `etag`, optional `dry_run` | Deletes one version, exactly as `DELETE .../step-type-registry/{id}` does. Step sequences naming the step type run its next highest version from then on, and their step fails if none is left. |
| `save_step_sequence` | `application`, `step_sequence` (the whole document), `etag`, optional `dry_run` | Replaces the application's step sequence, exactly as saving its **Step sequence** page or `PUT .../step-sequence-definition` does, and returns it with its new `etag`. The schema, where secrets may be referenced and which template variables exist are all checked, and a refusal gives the same reason REST does. |

## The launchbay skill

The **skill** teaches a connected app's model when to work with launchbay's configuration and where to read what launchbay accepts. It covers applications with their deployment rules and target variables, dimension groups, step sequences and step types. When someone writes or changes a step sequence, the model reads the [step sequences](step-sequences.md) guide with `get_guide` and the current step sequence with `get_step_sequence`, drafts the document, checks it with a dry run of `save_step_sequence`, and saves it once the person agrees. Without the `configure` scope it hands the document over to paste into the application's **Step sequence** page instead. Step types, application settings, dimension groups and target variables go the same way, with the [step types](step-types.md), [deployment requirements](deployment-requirements.md), [dimension groups](dimension-groups.md) and [target variables](target-variables.md) guides and their tools. See `adr/mcp-skill/skill-delivery.md` for why it is delivered this way.

The skill only comes from the MCP server, through `get_skill`, so getting it needs a grant like every other tool. Launchbay serves no file and no download link: the files come back as contents in the tool's response, and the connected app puts them where they belong.

### Installing it

Connect launchbay first (see [Connecting a client](#connecting-a-client)), then ask Claude to install the launchbay skill. What happens next depends on the app:

- **Claude Code**: Claude calls `get_skill` and writes the files to `~/.claude/skills/launchbay/` (or to `.claude/skills/launchbay/` in the current project, if you ask for that). Check that `/skills` lists `launchbay`; if it does not, start a new session.
- **Claude Desktop and claude.ai**: Claude calls `get_skill` and zips the files into `launchbay.zip`, with `launchbay/SKILL.md` at its root, for you to download. This needs code execution and file creation turned on. Upload the zip under **Settings → Capabilities → Skills**. On Team and Enterprise plans an owner may have to allow skills first.

### Keeping it current

The guides are served by the installation, so they always describe the version the person is connected to; only the short `SKILL.md` is installed. Its frontmatter records the installation version it was installed from, and `get_guide` returns the current one. When an installation upgrade makes them differ, the model says so and offers to install the skill again. Reinstalling is the same as installing: the new files replace the old ones.

### Where the guides come from

The guides are the docs in `docs/`, copied into `backend/internal/skill/guides/` so they can be embedded in the API binary. After changing a doc that is a guide, regenerate the copies and commit them with it:

```
cd backend && go generate ./internal/skill
```

CI fails when a copy differs from its doc. Which docs are guides, and under which topic, is listed in `backend/internal/skill/copyguides/main.go`. The skill's own files are in `backend/internal/skill/launchbay/`.

## Staying connected

A client gets a 1-hour access token and a refresh token. When the access token runs out, the client exchanges the refresh token at `/oauth/token` (`grant_type=refresh_token`, with its `client_id`) for a new pair, without the person signing in again.

- **Refresh tokens rotate.** Every refresh returns a new refresh token, and the old one stops working at once. A refresh token only works for the connected app it was issued to.
- **Reuse ends the grant.** Presenting a refresh token that has already been rotated away means two parties hold the grant's tokens, so the token has leaked: the whole grant is revoked, and the client's current access and refresh tokens stop working too. The person has to connect again. Of two refreshes sent at the same moment with the same token, at most one succeeds. Rotated-away tokens are remembered for 30 days; one presented after that is refused without revoking the grant.
- **30 days unused ends the grant.** Every refresh and every `/mcp` request counts as use. A grant nobody has used for 30 days is dead: its access token is refused on the next `/mcp` request and its refresh token is refused, and it disappears from the person's connected apps. A client used at least monthly never needs to sign in again.
- **Deleting a user ends their grants.** Their connected apps' access tokens fail on the next request, and their refresh tokens fail.

A dead grant's access token is refused on the very next `/mcp` request, not when it expires: every request checks the grant.

## Seeing and revoking connected apps

Each person sees the apps that can act as them under **Connected apps** on their **Preferences** page: the app's name, its scopes, when it was connected and when it was last used. **Revoke** (after a confirmation) ends the grant: the app's access token fails on its next request and its refresh token no longer works. To use the app again, connect it again. The section is not shown when `MCP_ENABLED` is off.

The page uses these API operations, documented in the OpenAPI spec under *Connected Apps*. They act only on the signed-in user's own grants; another user's grant is not found (404), including an admin's attempt at someone else's. There is no admin-wide list: deleting a user is how to cut off someone else's apps.

| Operation | Meaning |
|---|---|
| `GET /api/v1/auth/me/grants` | The caller's live grants. Revoked and idle-expired grants are not listed. |
| `GET /api/v1/auth/me/grants/{grant_id}` | One of them. |
| `POST /api/v1/auth/me/grants/{grant_id}/revoke` | Revoke it. `204`. |

All three answer `404` when MCP is not enabled.

## Cleanup

Registration is open, so connected apps that nobody approves would pile up. The worker runs a cleanup job every hour (and at start) that deletes:

- connected apps registered more than **7 days** ago that no grant ever referenced and that have no consent screen open. An app someone approved is kept, even after its grants have ended. A client whose unused registration was deleted gets an "unknown client" error; if it does not register again on its own, remove and re-add the connector.
- consent requests that expired without a decision.
- rotated-away refresh tokens older than 30 days.

## Troubleshooting

- **The client says it cannot connect or find the authorization server.** Check that `API_PUBLIC_URL/.well-known/oauth-protected-resource` loads from where the client runs, and that the `resource` in it is exactly the URL you added. A mismatch means `API_PUBLIC_URL` is not the address the client uses.
- **The browser lands on a LaunchBay page saying the request has expired or was already decided.** More than 10 minutes passed, or the page was reloaded after a decision. Connect again from the client.
- **"Connecting apps is not enabled on this installation."** The API is running without `MCP_ENABLED`.
- **A client that worked asks to sign in again.** Its grant ended: it was revoked, went unused for 30 days, or a rotated refresh token was reused (the API logs `Rotated refresh token reused; grant revoked`). Connect again.
- **The browser goes to the wrong frontend after `/oauth/authorize`.** Set `FRONTEND_BASE_URL` on the API.
