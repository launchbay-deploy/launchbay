# Deployment requirements

Three of an application's settings decide which versions it takes and where:

- **version requirements** say what a version must be for it to be created at all: its version type and the metadata and artifacts it must carry;
- **deployment requirements** say which versions may be deployed to which deploy targets. They are a list of **deployment rules**, each naming some deploy targets by their dimension values and holding the requirements a version must meet to be deployed there;
- **`allow_forced_deploys`** says whether a deploy may be forced past the deployment requirements, with a reason.

They are edited on the application's **Settings** page, and saved together with its name by one application update. Deployment rules are not a resource of their own: they are the `deployment_requirements.rules` of the application.

This is the reference for writing them: their shape, what each requirement accepts, how deployment rules match deploy targets, and what is refused when.

## The settings

This is an update body (`PUT .../application-groups/{app_group_id}/applications/{application_id}`) that sets all three:

```json
{
  "version_requirements": {
    "version_type": { "type": "semver", "prefix": "v" },
    "version_metadata_requirements": [{ "key": "git_sha" }]
  },
  "deployment_requirements": {
    "rules": [
      {
        "name": "Prod takes releases only",
        "match": { "dimensions": { "environment": ["prod"] } },
        "requirements": [{ "type": "semver_release_only" }]
      }
    ]
  },
  "allow_forced_deploys": false
}
```

| Field | Omitted | Sent |
|---|---|---|
| `name` | Kept. | Trimmed; empty, or taken by another application in the group ignoring case, is refused. |
| `version_requirements` | Kept. | **Replaces all of it.** `{}` removes every version requirement. |
| `deployment_requirements` | Kept. | **Replaces every deployment rule.** `{}` or `{ "rules": [] }` removes them all. |
| `allow_forced_deploys` | Kept. Off for a new application. | Set. |
| `shading_key` | Kept. None for a new application. | Set; `""` turns shading off. Must be one of the keys `version_metadata_requirements` declares, optional ones included. |
| `linkage_key` | Kept. None for a new application. | Set; `""` turns linkage off. Must be one of the keys `version_metadata_requirements` declares, optional ones included. |
| `info_url_key` | Kept. None for a new application. | Set, trimmed; `""` turns it off. Any key: it need not be declared. |

`shading_key` decides nothing about deploys: it is the version metadata key the release tree on the Versions tab shades versions by, so versions sharing a value (such as a hash of the database migrations) read as one area. `version_requirements` that stop declaring the shading key are refused unless the same update changes `shading_key` too.

`linkage_key` decides nothing about deploys either: it is the version metadata key whose equal values mark two versions as the same build, such as the commit they were built from. When exactly two versions share a value and one is a pre-release and the other a release, the release tree links them: the pre-release became the release. Two release versions sharing a value, or three versions or more, are flagged as a linkage conflict instead. `version_requirements` that stop declaring the linkage key are refused unless the same update changes `linkage_key` too.

`info_url_key` decides nothing about deploys either: it names the version metadata key whose value is a web address with more about a version, such as its pull request or CI run, which the release tree and the version list link to. Since a version need not have it, it is free text and need not be a key `version_metadata_requirements` declares. Only an http or https address counts; any other value is treated as none.

To change one deployment rule, read the application, change that deployment rule in the list, and send the whole list back. `null` counts as omitted. Unknown fields are refused, except inside a requirement's `config`, where keys its type does not read are ignored.

## Version requirements

Checked when a version is created, never when it is deployed.

| Field | |
|---|---|
| `version_type.type` | `semver`, the only type. Without a `version_type` any string is a version. |
| `version_type.prefix` | Optional. Every version must start with it, exactly (case counts), and the rest must be semver: with prefix `v`, `v1.4.0` is accepted and `1.4.0` and `V1.4.0` are not. Without a prefix the version must start with a digit, so `v1.4.0` is refused. |
| `version_metadata_requirements[]` | `key` (required), `type` (`string`, the only type and the default) and `optional` (default `false`). A required key must be present; a present key must hold a string. |
| `artifact_requirements[]` | `name` (required) and `optional` (default `false`). See [artifacts](#artifact-requirements). |

Semver is parsed leniently: `1` and `1.2` are accepted, as `1.0.0` and `1.2.0`, and so is a leading zero (`01.2.3`). `1.2.3.4` is not.

**When it is checked.** A version created as published is checked when it is created; a draft (`"draft": true`) is not, and is checked when it is published. Changing a published version's string or metadata checks it again against the requirements as they are then, artifacts included. Changing the requirements never rewrites or refuses versions that exist.

### Artifact requirements

A version with artifacts has to be uploaded in steps: create it as a draft, upload the artifacts, then publish it. So **while an application has any artifact requirement, even only optional ones, creating a version as published is refused** (`need to create a draft version first and upload artifacts before publishing`). Publishing refuses a version missing a required artifact, or one whose upload has not finished.

### The ordering rule follows the version type

Which version is newer is decided by the application's **ordering rule**: semver when the version type is `semver`, creation order when the application has no version type. `ordering_rule` (`semver` or `creation order`) from MCP's `get_application` says which. Setting or removing the version type changes it.

Under semver ordering the version type's prefix is removed before a version is parsed, and a version without the prefix does not parse. With no prefix configured a leading `v` parses anyway. Versions that do not parse sort below every one that does, and among themselves as strings. The ordering rule decides the latest version, the available upgrades and what counts as a downgrade for `no_downgrade`; no other deployment requirement reads it.

## Deployment rules

```json
{
  "name": "EU prod takes releases only",
  "match": { "dimensions": { "environment": ["prod"], "region": ["eu-west", "eu-north"] } },
  "requirements": [{ "type": "semver_release_only" }]
}
```

| Field | |
|---|---|
| `name` | Required when a deployment rule is created or edited. Refusals, the deploy dialog and forced deploys name the deployment rule by it. |
| `match.dimensions` | The deploy targets the deployment rule applies to. See [matching](#which-deploy-targets-a-deployment-rule-matches). |
| `requirements` | The [requirements](#requirements) a version must meet to be deployed there. |

An unnamed rule saved before names were required may be sent back unchanged, and keeps working; changing anything in it needs a name. Messages call an unnamed rule by its position: `Deployment rule 2`.

### Which deploy targets a deployment rule matches

A deployment rule matches a deploy target when, **for every dimension it names, the target's value is one of the values listed**. Values for one dimension are alternatives; dimensions are all required. So the deployment rule above matches `{environment: prod, region: eu-west, tier: web}` and not `{environment: prod, region: us-east}`. A dimension the deployment rule does not name matches any value.

- **Values are exact.** No globs, patterns or negation: `"prod*"` matches only a value spelled `prod*`, which no dimension group can declare, and is refused.
- **Only declared values.** Every dimension a deployment rule names must be one of the dimension group's, and every value one it declares. A deployment rule naming no value at all is refused, since it would apply to every deploy target.
- **Not an open dimension.** An open dimension has no declared values, so a deployment rule cannot name one (`dimension "branch" is open, so nothing can name one of its values; leave it out to match every value`). A deployment rule that leaves it out applies to every value on it.
- **Rotating dimensions** are named like fixed ones. When a deploy leaves the rotating dimension out, launchbay picks the value first and the deployment rules are matched against the target with the picked value. A pick the deployment rules refuse refuses the deploy; the rotation does not move on to the next value.
- **A dimension that does not apply** to a deploy target (its dimension group's applies rules leave the target without a value on it) never matches. A deployment rule naming `slot: [blue]` does not apply to a target that has no slot.
- **Give every dimension named at least one value.** `"region": []` beside another dimension is not refused, and makes the deployment rule match nothing.

**Every deployment rule that matches a deploy target applies, and all their requirements must be met.** There is no priority, and no deployment rule can loosen another: a deployment rule with no requirements adds nothing. A deploy target no deployment rule matches takes any version.

### Requirements

| `type` | `config` | Refuses a version that |
|---|---|---|
| `semver_release_only` | None. | is not a [release version](#release-versions). Only on an application whose version type is `semver`. |
| `version_pattern` | `pattern`, required. | does not match the pattern. Allowed on any application, whatever its version type. |
| `no_downgrade` | `compatibility_key`, optional. | is a [downgrade](#no-downgrades) on the deploy target, unless both versions have the same value for the compatibility key. Allowed on any application. |

#### Release versions

A release version is one that, once the application's version prefix is removed, starts with a digit and is semver with no pre-release part. Build metadata does not count as pre-release.

| Prefix | Release versions | Not release versions |
|---|---|---|
| none | `1.4.0`, `1.4.0+build.7`, `2` | `1.4.0-rc.1`, `v1.4.0`, `nightly` |
| `v` | `v1.4.0`, `v1.4.0+build.7` | `v1.4.0-rc1`, `1.4.0`, `V1.4.0` |

The prefix is read when the deploy is created, so changing it takes effect on the next deploy.

#### Version patterns

`config.pattern` is a regular expression in Go's [RE2 syntax](https://github.com/google/re2/wiki/Syntax), matched against **the whole version string, prefix included**: it is wrapped in `^(?:…)$`, so `\d+\.\d+\.\d+` matches `1.4.0` and not `1.4.0-rc.1` or `v1.4.0`. Do not add `^` or `$` yourself; they are harmless but redundant.

A pattern says only what a version must look like. There is no negative form and RE2 has no lookahead, so "anything but a nightly" has to be written as what is allowed. In JSON, every backslash is doubled: `"\\d+\\.\\d+\\.\\d+"`.

Try a pattern before saving it with `POST /api/v1/organizations/{org_id}/deployment-requirements/try-version-pattern`, body `{ "pattern": "...", "version": "..." }`. It answers `{ "valid": true, "matches": false }`, or `valid: false` with a `problem` when the pattern does not compile, judged exactly as the requirement would.

#### No downgrades

A downgrade is a deploy of a version older, by the application's [ordering rule](#the-ordering-rule-is-a-separate-setting), than the deploy target's **current version**: the version its most recent successful deploy left there. `no_downgrade` is the only requirement that looks at the deploy target as well as the version, and it reads the target as it is when the deploy is created.

- Deploying the current version again is a redeploy, not a downgrade. A deploy target with no current version (never deployed to, or a retired open value) cannot be downgraded.
- Each deploy target is judged on its own: a version can be a downgrade on prod and an upgrade on staging. In a rollout each target is judged when its turn comes; with a rotating dimension, against the picked value's current version.
- Without `config`, every downgrade is refused. With `{ "compatibility_key": "migrationHash" }`, a downgrade is allowed when the current version and the version being deployed have exactly the same value for that version metadata key (`"1"` and `1` differ). It is refused when the values differ or when either version has no value. Only those two versions are compared, never the versions between them.
- The application decides what the value means, typically a hash of the database migrations a version expects. A pre-release and its release that share a value can replace each other.
- A rollout checks every deploy target when it is created, against the current versions then, and again when each target's turn comes. A target that is a downgrade when the rollout is created refuses the rollout.
- `deployment-requirements-check` does not pick a rotating value. Name every dimension of the target; one that leaves out the rotating dimension matches no current version, so `no_downgrade` cannot refuse there. Preflight picks the value as a deploy would.

**Make the compatibility key a required version metadata key** (`version_requirements.version_metadata_requirements`, `optional: false`) when you set one. Saving is not refused without it, but every version created without the key is one no downgrade can reach or leave. Versions created before the requirement keep lacking it; give them the key or force the downgrade.

```json
{
  "name": "No schema downgrades in prod",
  "match": { "dimensions": { "environment": ["prod"] } },
  "requirements": [{ "type": "no_downgrade", "config": { "compatibility_key": "migrationHash" } }]
}
```

## Forced deploys

When an application has `allow_forced_deploys` on, a deploy may carry a force with a reason:

```json
{ "version_id": "...", "targets": { "environment": "prod" }, "force": { "reason": "prod is down and 2.1.0-rc.1 has the fix" } }
```

Over MCP it is `create_deploy`'s `force` input, `{ "reason": "..." }`. A force:

- **sets aside every deployment requirement that refuses** the version for the deploy target, including one that [cannot be evaluated](#fail-closed);
- **sets aside nothing else.** A target that is not a valid combination, a [deploy freeze](#deploy-freezes), a deploy already in progress to the same target, a target variable the steps read with no value, a secret reference that matches no secret (see [step sequences](step-sequences.md#when-things-are-checked)), or anything else that refuses a deploy still refuses it;
- **is recorded** on the deploy as `forced`: the `reason`, the `deployment_rules` it broke (by name, or `Deployment rule 2` for an unnamed one) and `forced_by` (the username, or `API key <prefix>`). The deploy history and the deploy's page show it as forced;
- **leaves no mark when nothing refused.** A force sent with a deploy the requirements allow is accepted and the deploy is not marked forced.

A force is refused on an application that does not allow forced deploys, even when nothing would refuse the deploy, and so is one with an empty or blank reason. Force only when a person asked for it.

## Deploy freezes

A **deploy freeze** refuses every deploy to some of an application's deploy targets, whatever the version, until someone lifts it. Use it for "no deploys to prod in us-east over Christmas". It is not a deployment requirement, and not part of the application's settings or their ETag: it is created and lifted on its own, on the **Settings** page or over the API, and takes effect straight away.

`POST .../applications/{application_id}/deploy-freezes`:

```json
{ "dimensions": { "environment": ["prod"], "region": ["us-east"] }, "reason": "No prod deploys over Christmas" }
```

- `dimensions` names deploy targets as a deployment rule's match does: values within a dimension are alternatives, every dimension named must match, and one left out matches every value. Left out or empty, it freezes **every** deploy target of the application. Naming a dimension or value the dimension group does not have, an open dimension, or a dimension with no values is refused with `400`.
- `reason` is required, and is shown to whoever is refused.

`GET .../deploy-freezes` lists them, oldest first, each with `created_by` and `created_at`; the application's detail has the same list as `deploy_freezes`. `DELETE .../deploy-freezes/{deploy_freeze_id}` lifts one. A freeze is not edited: lift it and create another. A deploy target under several freezes is frozen until all of them are lifted.

While a deploy target is frozen:

- every deploy to it is refused with `400`, naming the freeze, who created it and why, and preflight says the same. **A forced deploy is refused too.** To ship a fix, lift the freeze, deploy, and freeze again;
- a [rollout](rollouts.md) naming it is refused whole. One already under way has its deploy there refused when its turn comes, and `on_failure` decides what follows;
- a deploy already created runs to its end.

Anyone who can use the application can lift its freezes: launchbay has no permissions for this yet.

## Fail closed

A deployment requirement that cannot be evaluated refuses the deploy rather than letting it through. Saving refuses all of these, so they arise only from data saved before that check existed:

| Stored | Refuses with |
|---|---|
| an unknown `type` | `unknown requirement type 'require_approval'` |
| a version pattern missing or not compiling | `a version pattern needs a pattern`, `the version pattern '(\d+' does not compile: ...` |
| `semver_release_only` on an application whose version type is not semver | `release-only requires the application's version type to be semver` |
| a deployment rule or requirement that cannot be read at all | `the requirement cannot be read`. An unreadable deployment rule matches every deploy target. |

A forced deploy sets these aside like any other refusal.

## A worked example

An application on a dimension group with `environment` (`dev`, `staging`, `prod`). Prod takes only release versions, staging only release candidates such as `2.1.0-rc.3`, dev anything. An emergency fix may be forced. The update body:

```json
{
  "version_requirements": {
    "version_type": { "type": "semver" }
  },
  "deployment_requirements": {
    "rules": [
      {
        "name": "Prod takes releases only",
        "match": { "dimensions": { "environment": ["prod"] } },
        "requirements": [{ "type": "semver_release_only" }]
      },
      {
        "name": "Staging takes release candidates only",
        "match": { "dimensions": { "environment": ["staging"] } },
        "requirements": [
          { "type": "version_pattern", "config": { "pattern": "\\d+\\.\\d+\\.\\d+-rc\\.\\d+" } }
        ]
      }
    ]
  },
  "allow_forced_deploys": true
}
```

`version_requirements` is needed for `semver_release_only`, and replaces whatever version requirements the application had: add any metadata or artifact requirements it should keep. With it saved:

| Version | `dev` | `staging` | `prod` |
|---|---|---|---|
| `2.1.0-rc.3` | deploys | deploys | refused |
| `2.1.0` | deploys | refused | deploys |
| `2.1.0-rc3` | deploys | refused | refused |

Deploying `2.1.0-rc.3` to prod is refused with `400`:

```json
{
  "title": "Bad Request",
  "status": 400,
  "detail": "Deployment rule 'Prod takes releases only' refuses 2.1.0-rc.3: not a release version"
}
```

and `2.1.0` to staging with `Deployment rule 'Staging takes release candidates only' refuses 2.1.0: does not match version pattern '\d+\.\d+\.\d+-rc\.\d+'`. When several requirements refuse, each is listed, separated by `; `. MCP's `create_deploy` gives the same message. To let staging take releases too, make the release candidate part optional: `\\d+\\.\\d+\\.\\d+(-rc\\.\\d+)?`.

With `"force": { "reason": "..." }` the prod deploy goes through and is recorded as forced, breaking `Prod takes releases only`.

## Saving, over REST and MCP

`GET .../applications/{application_id}` returns the settings with an `ETag` header. `PUT` and `DELETE` on it require `If-Match` with that ETag: without it they are refused with `428`, and when the settings have changed since, with `412`; read again and reapply the change. `?dry_run=true` on `POST`, `PUT` or `DELETE` runs every check and keeps nothing.

The ETag covers the name, the dimension group, the ordering rule, both requirements, `allow_forced_deploys`, `shading_key`, `linkage_key` and `info_url_key`. **It does not cover the step sequence or the target variables**, which have ETags of their own, so saving either does not make an application's ETag stale.

`DELETE` deletes the application and everything it owns: its versions and their artifacts (and the stored artifact files), its deploys with their steps and logs, what is live where, its open values, step sequence and target variables, and its secrets with the values launchbay stored for them. It is refused with `409`, naming them, while a deploy of it has not finished. It cannot be undone.

Over MCP, `get_application` returns `version_requirements`, `deployment_requirements`, `allow_forced_deploys`, `shading_key`, `linkage_key`, `info_url_key` and the `etag`. `create_application` and `update_application` take the same fields, with the same omitted-means-kept convention; `update_application` and `delete_application` require the `etag`, and all three take `dry_run`. They need the `configure` scope, as do `create_deploy_freeze` and `lift_deploy_freeze`; `get_application` lists `deploy_freezes`. See [MCP](mcp.md).

## What is refused, and when

| | |
|---|---|
| **When the settings are saved** | `422`. Unknown fields and requirement types are refused by the schema. Then a deployment rule naming an open dimension is refused on its own. Otherwise every problem is listed in `errors`, each with a `message` and a `location` such as `body.deployment_requirements.rules[0].requirements[0].config.pattern`: a deployment rule without a name, a deployment rule naming no value, a dimension or value the dimension group does not declare, a version pattern missing or not compiling, a `compatibility_key` that is empty or not a string, `semver_release_only` without a semver version type, and changing the version type away from semver while a deployment rule requires release versions (located at `body.version_requirements.version_type`; remove those deployment rules in the same request). A deployment rule naming something the dimension group no longer declares is refused even when sent back unchanged. |
| **When the dimension group changes** | Making a dimension open is refused while a deployment rule names its values. Removing a dimension or value, or reassigning the application to another dimension group, is not refused: rules naming what is gone are left as they are, match nothing on it, and are refused on the next save of the deployment requirements. The reassign preview lists them. |
| **When a version is created or published** | The version requirements: type, prefix, metadata, and artifacts on publish. |
| **When a deploy is created** | `400`, after the deploy target is checked as a valid combination and before anything is written: every requirement of every matching deployment rule that refuses the version, or cannot be evaluated, unless the deploy is forced. A force on an application that does not allow it, or without a reason, is refused here too. |
| **Never** | What is already deployed. A new deployment rule leaves live versions alone, but redeploying one it refuses is refused. `no_downgrade` reads the deploy target's current version when the deploy is created, and does not re-judge it later. |

### Checking without deploying

- `POST .../deploys?preflight=true`, with the deploy's body, force included, says whether the deploy would go through: `valid`, every `refusals` entry, `allow_forced_deploys`, and `would_be_forced`.
- `POST .../applications/{application_id}/versions/{version_id}/deployment-requirements-check` with `{ "targets": [{ "environment": "prod" }, ...] }` lists, per deploy target, the requirements refusing the version there. It judges only the requirements, not whether the target is a valid combination.
- A version the requirements refuse for a deploy target is not one of its available upgrades, in the application's detail or from MCP's `get_application`, and the deploy dialog shows the target as blocked, naming the deployment rule.

## Troubleshooting

| What you see | What it usually means |
|---|---|
| A deployment rule never refuses anything | It names a dimension the deploy target has no value on, a value spelt differently from the dimension group's, a dimension with an empty list, or something a dimension group change removed. Check with `deployment-requirements-check`. |
| `release-only requires the application's version type to be semver` | `version_requirements.version_type` is not `semver`. Set it in the same update. |
| A release is refused as `not a release version` | The application's prefix: with prefix `v`, `1.4.0` is not a release, and without one `v1.4.0` is not. |
| A pattern refuses versions that look right | The pattern is matched against the whole string, prefix included: `\d+\.\d+\.\d+` does not match `v1.4.0`. Or a backslash was not doubled in JSON. Try it with `try-version-pattern`. |
| `a downgrade from 1.0.11, the current version` | `no_downgrade` refused a version older than the one live on that deploy target. Deploy a newer version, force it, or set a compatibility key. |
| `... and 1.0.8 has no migrationHash to compare` | One of the two versions lacks the compatibility key. Make the key a required version metadata key so new versions carry it; for older ones, force the downgrade. |
| `does not allow forced deploys` | Set `allow_forced_deploys: true` on the application, or deploy without `force`. |
| A forced deploy is still refused | A force sets aside only deployment requirements. The message names what else refused it: the target, a deploy in progress, a target variable or a secret. |
| Saving is refused although nothing about the deployment rules changed | A deployment rule names a dimension or value the dimension group no longer declares, or the version type is changing away from semver while a deployment rule requires releases. |
| `412` on saving | Someone changed the application's settings since you read them. Read again and reapply the change. |
| Creating a version as published is refused, asking for a draft | The application has artifact requirements. Create a draft, upload the artifacts, then publish. |
