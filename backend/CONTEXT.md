# Backend

The Launchbay deployment platform: an API and worker (the control plane) plus satellites that run deploy steps close to the target infrastructure.

## Language

### Installation

**Installation**:
One running Launchbay, with its own server configuration and exactly one sign-in method, serving one or more organizations. Its version, and whether it offers an MCP server, are facts about the installation rather than about any organization.
_Avoid_: instance, server, deployment (that word belongs to deploys)

**Operator**:
Whoever runs an installation and sets its server configuration: which features are enabled, which installation-level backends exist, which identity provider is trusted. Not a role inside any organization; an organization admin is not an operator, and cannot change what the operator configured.
_Avoid_: admin, administrator (those are organization roles), sysadmin

**Satellite**:
A long-running process an organization runs next to the systems its deploys change: in a Kubernetes cluster, on a Docker host, or as a service with shell access directly on a host or VM. It declares the deploy targets it serves and the step types it can run, takes the deploy steps that match from the installation, and runs them there. It is the only part of Launchbay that can read a decentralized backend's secrets. It belongs to an organization, never to an application or dimension group. Distinct from the worker, which runs steps inside the control plane.
_Avoid_: agent, runner, executor

### Deploy targets

**Dimension**:
One axis a deploy can vary along, such as environment or region. An application's dimension group declares which axes it has, the type of each, and what each may hold.

**Dimension Type**:
How a dimension's values come to be and which one a deploy gets: fixed, rotating or open. Declared per dimension in the dimension group, so it is the same for every application that uses the group. A group has at most one rotating dimension.
_Avoid_: dimension kind, special dimension

**Fixed Dimension**:
A dimension whose values are a list declared in the dimension group, and whose value a deploy's creator always names. What every dimension was before dimension types existed. Each value is listed once and is a DNS label, the same form an open value takes (as is a rotating dimension's); anything else is refused when the group is saved, never rewritten. A value saved before that rule keeps working, but the group cannot be saved again until it is changed.

**Rotating Dimension**:
A dimension whose values are a declared list, like a fixed dimension's, but whose value is chosen by Launchbay when the deploy's creator leaves it out: the next value in turn among the deploy targets that differ only on this dimension, counting from the one whose last deploy succeeded most recently, so a value whose deploy failed is chosen again before the rotation moves past it. Naming a value explicitly is allowed and skips the choice. Launchbay only picks the next value; it has no notion of which value is live or takes traffic. While a deploy to any of those targets has not finished, Launchbay refuses to choose. "Every value" means naming each one: one deploy per value, none chosen.
_Avoid_: A/B dimension, slot dimension, blue/green

**Rotation Mode**:
How a rotating dimension picks the next value. **Cycle** (the default) takes the next value in turn whatever the version, so each new version lands on one value first. **Fill** takes the first value, in declared order, not already running the version being deployed, and refuses when every value runs it. Declared on the dimension.
_Avoid_: version bump policy, strategy

**Open Dimension**:
A dimension with no declared values: a deploy's creator names any value, and that value comes into being for the application when the first deploy to it is created, whatever that deploy's outcome. Which values exist is a fact about one application's deploys, never about the dimension group, so two applications sharing a group each have their own. Nothing else names a specific open value: rules, target variable entries and deployment requirements can only name fixed and rotating values, and so match any open value. A satellite is the exception: it declares its own targets, belongs to the organization rather than to a dimension group, and may name open values, taking only the deploys to the values it names; one that leaves the dimension out, or names `*`, takes every value. Steps read it as `target.<dimension>`. A value is lowercase letters, digits and hyphens, as in a DNS label; anything else is refused, never rewritten. A fixed dimension made open keeps the values applications had deployed to, as they are: each becomes an open value of that application, and can be deployed to again even if it is not in that form.
_Avoid_: ephemeral dimension (until values expire on their own), dynamic dimension

**Applies (a dimension, to a deploy target)**:
Whether a deploy target has a value on a dimension at all. A dimension of any type applies everywhere unless the dimension group's rules say it applies only somewhere, such as a branch only when environment is dev, or a slot only in prod; elsewhere the target has no value on it. A condition on a dimension the target has no value on never matches, negated or not: "slot applies when region is not us" does not apply to a target with no region. Applies rules may chain (a dimension applying only where another one does) but not depend on each other in a circle.

**Open Value**:
One value of an open dimension that has been deployed to for an application. It is active until someone retires it, and retired afterwards until it is deployed to again.
_Avoid_: branch (that is one use of it), ephemeral target

**Retire (an open value)**:
Moving an open value from active to retired for one application: it no longer has a current version, but its deploys stay in the deploy history, and deploying to it again brings it back. Refused while a deploy to it has not finished. Retiring runs nothing against the infrastructure.
_Avoid_: delete, undeploy, tear down

**Deploy Target**:
One value on every dimension that applies to it, naming exactly where a deploy goes. The value on a rotating dimension may have been chosen by Launchbay rather than the deploy's creator; on an open dimension it may be one nothing else has deployed to yet. It is what a target variable's entries and a satellite's targets are matched against.
_Avoid_: environment (for the whole target), combination (on its own)

**Valid Combination**:
A deploy target the dimension group's rules permit. The rules narrow the product of every dimension's values, so a group with three environments, four regions and three tenants has thirty-six combinations before rules and fewer after. Only a valid combination can be deployed to. An open dimension adds no values to the product: a target is judged on its fixed and rotating values and on which open dimensions apply to it, and any value on an open dimension that applies is valid.
_Avoid_: possible combination, permutation

**Invalid Combination**:
A deploy target an application's deploys were made against that its current dimension group does not permit, because a dimension, a value or a rule changed after those deploys ran, or because the application was reassigned to a different group. Reassigning back can make it valid again. A deploy keeps the dimensions it ran with, so nothing can deploy to such a target again and nothing can supersede what is already there. It stays in the deploy history until someone deletes it from the application's Settings tab, which permanently removes the application's finished deploys to invalid combinations with everything they own (steps, satellite jobs, logs and current-version rows) but never a version. Anything judging whether an application is healthy leaves it out.
_Avoid_: orphaned deploy, stale target, dead combination

**Reassign (an application's dimension group)**:
Pointing an application at a different dimension group. It changes which deploy targets are valid combinations for that application and nothing else: no deploy, current version, deployment requirement, target variable or secret is changed or removed, so whatever the new group does not permit becomes an invalid combination. Refused while the application has a deploy that has not finished. Distinct from editing a dimension group, which changes the group for every application that uses it.
_Avoid_: change dimension group (ambiguous with editing the group), move, migrate

**Target Variable**:
A named value an application's steps can read, whose value depends on the deploy target. It is the only thing whose value depends on the deploy target: a secret never does. It holds entries; each entry names the deploy targets it applies to by listing exact values for some dimensions (dimensions it does not name match anything) and holds either one string or the name of a secret. A target variable's entries are all strings or all secret names, never a mix; one made of secret names is a secret-valued target variable, and is treated wherever it is read as a secret reference would be. For a deploy target, the entry that applies is the one with the highest priority, and among those the one naming the most dimensions, so an entry naming no dimensions is the default. Two entries that would still tie on some valid combination with different values are not allowed. The value is decided when a deploy is created and kept with the deploy; a deploy whose steps read a target variable with no value for its deploy target is refused. Belongs to one application.
_Avoid_: dimension metadata, metadata (that is a version's), dimension combination metadata value, scoped secret, secret binding

**Secret Entry**:
An entry of a target variable that names a secret instead of holding a string. The name is looked up by the scope walk from the application, exactly as a secret reference is, and the entry says which secret a deploy target gets; the secret's scope only says who may use it.
_Avoid_: secret binding, bound secret

### Templates

**Template Variable**:
Anything a step's spec can read as `{{ root.name }}` when a deploy renders it. Every template variable lives under a namespace; nothing user-defined is a top-level name. A reference to a template variable that does not exist refuses the save of the step sequence, or the deploy, rather than rendering empty, unless the template says it is optional: a `default` filter, a tag, or an `{% if %}` that tests it.
_Avoid_: flat variable, variable (bare, when the source matters)

**Namespace**:
One reserved top-level name under which a single source's template variables live: `target` (dimension values), `version` (the version, its metadata and its artifacts), `deploy` (facts about this deploy, such as who started it and the version it replaces), `vars` (target variables), `secrets`, and `inputs` (reserved). The namespace says where a value came from, so two sources can never collide.
_Avoid_: prefix, scope (that word belongs to secrets and grants)

### Versions

**Latest Version**:
An application's newest version by the application's own ordering rule: semver order when the application uses semver versioning, otherwise creation order. It is not the most recently created version unless those two coincide.
_Avoid_: highest version, newest version (when it means most recently created)

**Ordering Rule**:
How an application decides which of two versions is newer. Semver when the application uses semver versioning, which means its version type is semver (there is no other switch for it), parsing each version once the application's version prefix is removed (a version without the prefix does not parse), with unparsable versions sorting below every parsable one and among themselves by string. Creation time otherwise. Equal versions are ordered by creation time, but neither is newer than the other.
_Avoid_: comparison mode, sort mode

**Available Upgrade**:
A published version newer, by the [[Ordering Rule]], than the version live on a deploy target, that the target's deployment requirements do not refuse. Equal versions are never upgrades of each other.
_Avoid_: newer version, pending version

**Downgrade**:
A deploy of a version older, by the [[Ordering Rule]], than the deploy target's current version: the version its most recent successful deploy left there. Deploying the current version again is a redeploy, not a downgrade, and a deploy target with no current version cannot be downgraded. Judged per deploy target, so a version can be a downgrade on one target and an upgrade on another.
_Avoid_: rollback (that suggests undoing a deploy), revert

**Release Version**:
A version of an application that uses semver versioning which, once the application's version prefix is removed, is a valid semver version with no pre-release part. Build metadata does not stop it being a release: `1.4.0+build.7` is one, `1.4.0-rc1` is not. Only an application that uses semver versioning has release versions at all.
_Avoid_: stable version, GA, non-prerelease

**Pre-release Version**:
A version of an application that uses semver versioning which, once the application's version prefix is removed, is a valid semver version with a pre-release part. It is a pre-release of the release version it would become, the one with the same major, minor and patch, whether or not that release version exists yet: `1.4.1-feat-c.3` is a pre-release of `1.4.1`.
_Avoid_: branch build, feature version, unreleased version

**Pre-release Line**:
The pre-release versions of one release version whose pre-release parts are the same once trailing all-numeric identifiers are dropped. `1.4.1-feat-c.2` and `1.4.1-feat-c.3` are on the line `feat-c` of `1.4.1`, and `1.4.1-rc.1` is on its line `rc`. It is usually one feature branch's builds, but Launchbay knows nothing about branches; it reads only the version string.
_Avoid_: branch, track, stream

**Base Release**:
Of a pre-release version, the release version it was branched from, read from the version string alone. For a pre-release of `x.y.z` with `z` above 0, it is `x.y.(z-1)`, whether or not that release version exists: `1.4.1-feat-c.3` has base release `1.4.0`. When `z` is 0 (a minor or major bump), it is the newest release version older than `x.y.z` that exists; when nothing was released before it, there is none (`1.0.0-rc.1` of a new application), and the release tree draws such lines from a start dot at the oldest end of the baseline. It is where the release tree draws the pre-release line, and is distinct from the release version the pre-release will become.
_Avoid_: parent version, origin, branch point

**Shading Key**:
The version metadata key an application names so that its release tree shades together the versions that share a value for it, such as a hash of the database migrations. One of the keys its version metadata requirements declare; none by default, which means no shading. A version without a value for it is left unshaded. Independent of any compatibility key, though both are often the same key.
_Avoid_: grouping key, group-by key, category

**Linkage Key**:
The version metadata key an application names so that its release tree can tell which versions are the same build, such as the commit they were built from: two versions with the same value for it are the same build under two version strings. When exactly two versions share a value and one is a pre-release version and the other a release version, the pre-release *became* the release, whatever their version numbers, and the tree draws a line between them. Any other sharing of a value, two release versions or three versions or more, is a linkage conflict, which the tree flags rather than links. Two pre-release versions sharing a value are neither. One of the keys its version metadata requirements declare; none by default, which means no lines. A version without a value for it is linked to nothing.
_Avoid_: link key, promotion, identity key

**Info URL Key**:
The version metadata key an application names whose value, for a version that has one, is a web address with more about that version, such as its pull request or build. Free text rather than one of the keys its version metadata requirements declare, since a version need not have it; none by default. Only an http or https address counts: anything else is as if the version had none.
_Avoid_: details key, URL field, link (bare)

### Deployment requirements

**Deployment Rule**:
One application's statement that deploys to some of its deploy targets must meet some deployment requirements. It names the targets by listing values for some dimensions, as a target variable entry does: values for one dimension are alternatives, and every dimension it names must match. Every rule that matches a deploy target applies, and all of their requirements must be met. Always written with its qualifier, because a bare "rule" is the dimension group's.
_Avoid_: rule (bare), policy, gate, guard

**Deployment Requirement**:
One check a version must pass to be deployed to the deploy targets a deployment rule names, such as being a release version or matching a version pattern. It judges a deploy when the deploy is created, against the deploy target as it is at that moment, and never re-judges what is already running, so adding one leaves live versions alone but refuses redeploying them. A version that does not meet one is left out of the target's available upgrades, and only a forced deploy can take it there. One that cannot be evaluated refuses the deploy rather than letting it through, and one that could never be evaluated, such as release-only on an application that does not use semver versioning, is refused when the rule is saved.
_Avoid_: constraint, check (bare), version requirement (that is a version's, checked when it is created)

**Version Pattern**:
A deployment requirement that the whole version string, prefix included, matches a regular expression. It says only what a version must look like, never what it must not.
_Avoid_: version regex, version filter

**No Downgrade**:
A deployment requirement that refuses a downgrade. Given a compatibility key, it refuses only a downgrade to a version whose value for that key differs from the current version's, or that either version lacks. Only the two versions are compared, never the versions between them.
_Avoid_: downgrade guard, downgrade policy, rollback protection

**Compatibility Key**:
A version metadata key whose value is the same on two versions exactly when either can replace the other on a deploy target, such as a hash of the database migrations a version expects. Launchbay only compares values; what makes two versions compatible is the application's to decide.
_Avoid_: migration hash (that is one use of it), schema version

**Forced Deploy**:
A deploy that went ahead although one or more deployment requirements refused its version for its deploy target. Possible only on an application that allows forced deploys, and none does by default. It sets aside every deployment requirement, including one that cannot be evaluated, and nothing else: a deploy target that is not a valid combination, a deploy freeze, a deploy already in flight or a missing target variable still refuses it. It records who forced it, why, and which deployment rules it broke, and stays marked as forced in the deploy history.
_Avoid_: override, bypass, emergency deploy

**Deploy Freeze**:
A standing refusal of every deploy to some of an application's deploy targets, whatever the version, for as long as the freeze exists. It names the deploy targets by dimension values as a deployment rule does, or covers all of them when it names none, and records who created it, when and why. Nothing gets past it: not a forced deploy, not a rollout. It judges a deploy when the deploy is created, so one already created runs to its end. It ends only by being lifted, which deletes it, and is never edited. A deploy target can be under several, and is **frozen** until every one is lifted.
_Avoid_: lock (that is a rollout's, and comes free by itself), block, deployment window

### Rollouts

**Rollout**:
One request to take one version of one application to several deploy targets, in an order its creator gives. It is an event with a start and an outcome, not a container anything belongs to. A deploy belongs to at most one rollout, and a deploy made on its own belongs to none. A rollout names its deploy targets when it is created, each one exactly: it never leaves a rotating dimension's value for Launchbay to choose. Each deploy comes into being only when its turn comes, so everything decided when a deploy is created, such as target variables, pinning and deployment requirements, is decided then and not when the rollout was. A rollout that could not start is refused whole: every deploy target is checked when it is created. It ends as succeeded when every deploy target's deploy succeeded, as failed when one did not, or as stopped; once ended it is over, and what is left is a new rollout.
_Avoid_: deploy group (a group is something long-lived that things belong to, as an application group or a dimension group is), batch, release, deployment

**Rollout Mode**:
How a rollout goes through its deploy targets. **One at a time**: each deploy must finish before the next deploy target's is created. **All at once**: every deploy is created straight away, in the rollout's order, and they run alongside each other.
_Avoid_: strategy, serial/parallel (in prose)

**On Failure (a rollout's)**:
What a rollout does when a deploy target's deploy fails, is cancelled, or is refused when its turn comes: **stop**, the default, ends the rollout there as failed and leaves the later deploy targets alone; **continue** goes on to the next. An all-at-once rollout can only continue, since nothing is waiting on anything. A rollout never waits for a deploy target to become free.
_Avoid_: error policy, failure strategy

**Locked (a deploy target, by a rollout)**:
Claimed by a rollout that has not finished with it, so nothing but that rollout can deploy to it: not a deploy made on its own, not another rollout, not a forced deploy. A deploy target is locked from the moment its rollout is created until that rollout's deploy to it has ended, or the rollout has ended without reaching it. So a rollout's deploy targets come free one by one as it moves on, and all the ones it has not reached come free at once when it is stopped or fails. Two rollouts on one application can run together as long as they share no deploy target. Distinct from a deploy target that merely has a deploy that has not finished, and from one under a deploy freeze.
_Avoid_: reserved, busy (that is a deploy target with an unfinished deploy), queued

**Stop (a rollout)**:
Telling a rollout to create no more deploys. The deploy under way is left alone and runs to its end; the deploy targets after it are never deployed to by this rollout, and stop being locked straight away. Only a one-at-a-time rollout can be stopped: an all-at-once one has created every deploy already. Distinct from cancelling a deploy, which acts on a deploy that is running.
_Avoid_: cancel (that is a deploy's), abort, pause (a stopped rollout does not resume)

### Secrets

**Secret**:
A named pointer to a value held somewhere else: a scope, a name, the backend the value lives in and the path to it within that backend. A deploy step references it by name; no user can read it back through Launchbay. The value is not part of the secret. See [[Secret Value]].
_Avoid_: credential, variable, env var, key

**Secret Value**:
What reading a secret yields. It lives in the secret's backend and never in Launchbay's own records of the secret; the control plane holds one only in transit, for a worker-run step, and not at all when a satellite resolves it. The built-in database backend is the single case where the store happens to be Launchbay's own database.
_Avoid_: secret (for the value), plaintext, password

**Secret Path**:
Where a secret's value lives inside its backend, written in that backend type's own syntax: `mount/path#field` for Vault, `namespace/name/key` for a Kubernetes Secret. The syntax varies by type and usually names a location plus a selector for which field at that location. Launchbay derives the path when it creates a secret and is given one when a secret is registered. A deploy does not pin it: each step resolves whatever path the secret carries at the moment that step is dispatched.
_Avoid_: backend key, key (bare), location. The database column and the API field are spelled `backend_key`, which is the same thing.

**Secret Backend**:
The external or built-in store that holds a secret's value. Launchbay records which backend a secret lives in and always reads the current value from it; it never keeps versions. Its name identifies it everywhere, including to a satellite, which reads that backend's [[Satellite Setting]]s from variables built on the name.
_Avoid_: vault (as a generic term), provider, store

**Satellite Setting**:
One environment variable a satellite reads to reach a backend, named after that backend: `SATELLITE_TEAM_VAULT_VAULT_ADDR` for a backend called `team-vault`. Which settings a backend has depends only on its type, and a type may have none. Launchbay never sets them; it only says which ones a backend will need, because declaring a backend does nothing to any satellite.
_Avoid_: connection settings, credentials, satellite config, agent setting

**Centralized Backend**:
A secret backend the control plane can read from and write to. The built-in database backend is one.

**Decentralized Backend**:
A secret backend that only satellites can reach. The control plane holds references into it but can never read or write values. A secret in a decentralized backend can only be registered, never created.

**Writable (backend type)**:
A property of a backend type: Launchbay may create secrets in it, writing values at paths it derives. Vault and the built-in database are writable; Kubernetes Secret is not, by choice. A secret can be created only in a backend whose type is writable and whose instance is centralized.

**Verifiable (backend type)**:
A property of a backend type: the control plane can check that a registered [[Secret Path]] holds something. Registration into a backend that is not verifiable is taken on trust and can only fail at resolution time.

**Installation-level Backend**:
A secret backend configured by the operator for the whole installation, in server configuration. May be centralized or decentralized. May be offered to all organizations or to an allowlist.

**Organization-level Backend**:
A secret backend one organization declared for its own use, without an operator. Always decentralized: Launchbay records that the store exists and never reads it. Its name and type are immutable, because every secret in it records the name.

**Create (a secret)**:
Supplying a value so that Launchbay writes it into a centralized backend, at a [[Secret Path]] Launchbay derives from the secret's scope and name.

**Register (a secret)**:
Attaching an existing [[Secret Path]] to a secret name and scope, without Launchbay writing a value. The only way to add a secret from a decentralized backend.

**Secret Scope**:
The organization, application group, or application that owns a secret. A secret is visible to its own scope and every narrower scope beneath it. A narrower scope's secret of the same name shadows a wider one. Within one scope a name is unique.

**Secret Reference**:
The mention of a secret by name inside a step sequence, written `{{ secrets.NAME }}` and nothing else. Any other spelling that mentions secrets is malformed and is rejected rather than rendered.

**Pinning**:
Choosing, when a deploy is created, which secret each secret reference and each secret-valued target variable will use for that application, by the scope walk. A secret-valued target variable first picks its entry for the deploy target; the secret that entry names is then pinned like any reference, and the target variable's value on the deploy is that reference's placeholder token. A pinned reference is recorded on the deploy by name, scope and backend, with a placeholder token; a reference that matches no secret rejects the deploy. The secret path is deliberately not among what is pinned, so a path corrected mid-deploy takes effect for every step not yet dispatched.
_Avoid_: resolving (for this step)

**Placeholder Token**:
The opaque string a pinned reference becomes in a rendered step, standing in for the value until the process running the step replaces it. A token says nothing about the secret; the token map does.

**Resolution**:
Turning a placeholder token into its value at execution time. Happens on the satellite for satellite-run steps and in the worker for worker-run steps. A token that cannot be resolved fails the step before it executes.

**Masking**:
Replacing a resolved secret value with a placeholder wherever the process holding that value emits output, so the value never appears in deploy logs or process logs.

### Sign-in

**Sign-in Method**:
How people prove who they are to an installation: Password or OIDC, exactly one per installation. Any installation people actually use signs in with OIDC; Password is for local development and tests, with users only from the seeder. Machines (satellites, the CLI) never use it; they use API keys.
_Avoid_: auth mode, auth provider, login type

**Identity Provider**:
The single external OIDC issuer an installation trusts when its sign-in method is OIDC, such as Microsoft Entra ID, Google or Auth0. Chosen by configuration, never by code.
_Avoid_: auth provider, OAuth provider, IdP (in prose)

**Identity**:
A user's link to one way of proving who they are: a password, or a subject at the identity provider. A user can hold several; an identity belongs to exactly one user.
_Avoid_: account, login, credential

**Linking**:
Attaching a new identity to an existing user on their first OIDC sign-in, by matching the email the identity provider vouches for against the user's email. The only way an OIDC identity comes into being; a sign-in that matches no user is refused.
_Avoid_: auto-provisioning, registration, auto-link

**Connected App**:
A program a user lets act as them, such as Claude Desktop or Claude Code. It never sees the user's identity; it is handed a grant after the user signs in with the installation's sign-in method and approves it. Any program can register itself as one, so being a connected app vouches for nothing until a user grants it.
_Avoid_: OAuth client, MCP client, integration, connection

**Skill**:
Instructions a connected app installs so its model knows when and how to work with launchbay's configuration, such as step sequences, step types and dimension groups, and how to start and stop a rollout. It belongs to one version of the installation and holds no reference material of its own: for that it asks the MCP server, so what it knows cannot drift from what the installation does. Only a connected app holding a grant can retrieve it.
_Avoid_: plugin, prompt, local agent

**Grant**:
A user's consent for one connected app to act as them, limited by scopes and valid for exactly one resource; today the only resource is the MCP server. A grant belongs to exactly one user and one connected app, and a user holds at most one per connected app: approving again replaces it. It ends when the user or an admin revokes it, when it goes unused for 30 days, or when the user is deleted. Whatever a connected app does is done by the user, through that grant.
_Avoid_: authorization (that word is for roles and permissions), consent, session, token

**Scope**:
One kind of action a grant permits: `read` to look at applications, deploy targets, deploys and their configuration, `deploy` to start or cancel deploys, and `configure` to change step sequences, step types, dimension groups, deployment rules, deploy freezes and target variables. A grant never permits more than the user it belongs to could do.
_Avoid_: permission (that is a role's), grant type
