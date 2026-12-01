# Deployment Requirements

Deployment requirements allow defining rules that must be satisfied before a version can be deployed to specific dimension combinations. This is different from `version_requirements` which validates versions at creation/publish time - deployment requirements are enforced at deploy time based on the target dimension combination.

## Schema

The `deployment_requirements` field is stored as JSONB on the Application entity:

```json
{
  "rules": [
    {
      "name": "Production requires stable releases",
      "match": {
        "dimensions": {
          "env": ["prod"]
        }
      },
      "requirements": [
        { "type": "semver_release_only" }
      ]
    }
  ]
}
```

### DeploymentRequirements

| Field | Type | Description |
|-------|------|-------------|
| `rules` | `DeploymentRule[]` | List of deployment rules to evaluate |

### DeploymentRule

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | `string` | Yes (for new or edited rules) | Human-readable name for this rule. Refusals and forced deploys name the rule by it |
| `match` | `DeploymentRuleMatch` | Yes | Conditions for when this rule applies |
| `requirements` | `DeploymentRequirement[]` | Yes | Requirements that must be satisfied |

### DeploymentRuleMatch

| Field | Type | Description |
|-------|------|-------------|
| `dimensions` | `map[string][]string` | Dimension values to match. Values within a key are OR'd, keys are AND'd. Example: `{"env": ["prod", "staging"], "region": ["us"]}` matches `(env=prod OR env=staging) AND region=us` |

### DeploymentRequirement

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | `string` | Yes | Requirement type identifier (enum) |
| `config` | `map[string]any` | No | Type-specific configuration |

## Implemented Requirement Types

### `semver_release_only`

Requires the version to be a semver release version (no pre-release suffix like `-beta1`, `-rc1`, `-alpha`).

**Config:** None

**Example:**
```json
{
  "type": "semver_release_only"
}
```

Only allowed on an application whose version type is `semver`. The application's configured prefix is removed before parsing; no other prefix is stripped. Build metadata does not make a version a pre-release.

**Valid versions:** `1.0.0`, `2.3.4`, `1.4.0+build.7`, `v1.0.0` (if prefix `v` configured)
**Invalid versions:** `1.0.0-beta1`, `2.0.0-rc1`, `1.0.0-alpha.1`, `v1.0.0` (if no prefix configured)

### `version_pattern`

Requires the whole version string, prefix included, to match a regular expression. The pattern is implicitly anchored (a full match, as if wrapped in `^(?:…)$`) and uses Go's RE2 syntax. It only says what a version must look like; there is no negative form. Allowed on any application, whatever its version type.

**Config:**
```json
{
  "type": "version_pattern",
  "config": {
    "pattern": "\\d{4}\\.\\d{2}\\.\\d{2}-release"
  }
}
```

A pattern that does not compile, or a missing one, is refused on save and refuses the deploy. `POST /api/v1/organizations/{org_id}/deployment-requirements/try-version-pattern` tries a version against a pattern exactly as the requirement would, so the settings editor can offer a try box without re-implementing Go's regular expressions in the browser.

### `no_downgrade`

Refuses a downgrade: a version older, by the application's ordering rule (semver, or creation time for an application that does not use semver versioning), than the deploy target's current version, the version its most recent successful deploy left there. Deploying the current version again is not a downgrade, and a target with no current version cannot be downgraded. It is the only requirement that looks at the target as well as the version, and it does so as the target is when the deploy is created. An application that never wants downgrades on some targets includes it in a rule matching those targets. One that never minds them leaves it out.

**Config:**
```json
{
  "type": "no_downgrade",
  "config": {
    "compatibility_key": "migrationHash"
  }
}
```

`compatibility_key` is optional. Without it, every downgrade is refused. With it, a downgrade is allowed when the current version and the version being deployed have exactly the same value for that version metadata key. It is refused when the values differ, or when either version has no value, because a missing value cannot be evaluated. The application decides what a matching value means, typically a hash of the database migrations a version expects:

| Version | `migrationHash` |
|---------|-----------------|
| `1.0.9` | `xyz` |
| `1.0.10` | `xyz` |
| `1.0.11-pre1` | `xxx` (new migration) |
| `1.0.11` | `xxx` |

From `1.0.10`, a downgrade to `1.0.9` is allowed. From `1.0.11`, a downgrade to `1.0.10` is refused, but a downgrade to `1.0.11-pre1` is allowed, so pre-releases and their release share a key value naturally.

A refusal names the current version, the version being deployed and, when there is a compatibility key, both values (or that one is missing). Like any requirement, it can be forced. It is judged per deploy target, so in a rollout each target is judged when its turn comes, and with a rotating dimension each target is judged against the current version of the value Launchbay picked. The deploy-row redeploy action goes through the same check.

Saving a rule whose compatibility key is not a required version metadata key is allowed. The settings editor shows a hint, and the skill guide tells connected apps to make the key required in `version_requirements`.

## Future Requirement Types

The `type` + `config` pattern allows easy addition of new requirement types:

### `semver_minimum_version`

Requires the version to be greater than or equal to a minimum version.

**Config:**
```json
{
  "type": "semver_minimum_version",
  "config": {
    "minimum": "2.0.0"
  }
}
```

### `require_previous_deployment`

Requires the version to have been successfully deployed to another dimension combination first (e.g., must deploy to staging before prod).

**Config:**
```json
{
  "type": "require_previous_deployment",
  "config": {
    "dimensions": {
      "env": "staging"
    }
  }
}
```

### `require_approval`

Requires manual approval from specified approvers before deployment.

**Config:**
```json
{
  "type": "require_approval",
  "config": {
    "approvers": ["team-lead", "release-manager"],
    "min_approvals": 1
  }
}
```

### `deployment_window`

Restricts deployments to specific time windows (e.g., business hours only for production).

**Config:**
```json
{
  "type": "deployment_window",
  "config": {
    "timezone": "America/New_York",
    "windows": [
      {
        "days": ["Mon", "Tue", "Wed", "Thu", "Fri"],
        "start": "09:00",
        "end": "17:00"
      }
    ]
  }
}
```

### `require_artifact`

Requires specific artifacts to be present on the version before deployment.

**Config:**
```json
{
  "type": "require_artifact",
  "config": {
    "artifacts": ["security-scan-report.json", "test-results.xml"]
  }
}
```

### `max_concurrent_deploys`

Limits the number of concurrent deployments to this dimension combination.

**Config:**
```json
{
  "type": "max_concurrent_deploys",
  "config": {
    "max": 1
  }
}
```

## Example Configurations

### Simple: Production requires stable releases

```json
{
  "deployment_requirements": {
    "rules": [
      {
        "name": "Production requires stable releases",
        "match": {
          "dimensions": { "env": ["prod"] }
        },
        "requirements": [
          { "type": "semver_release_only" }
        ]
      }
    ]
  }
}
```

### Complex: Multiple rules with different requirements

```json
{
  "deployment_requirements": {
    "rules": [
      {
        "name": "Production requires stable releases and staging first",
        "match": {
          "dimensions": { "env": ["prod"] }
        },
        "requirements": [
          { "type": "semver_release_only" },
          {
            "type": "require_previous_deployment",
            "config": { "dimensions": { "env": "staging" } }
          },
          {
            "type": "deployment_window",
            "config": {
              "timezone": "America/New_York",
              "windows": [{ "days": ["Mon", "Tue", "Wed", "Thu"], "start": "09:00", "end": "16:00" }]
            }
          }
        ]
      },
      {
        "name": "EU Production requires minimum version",
        "match": {
          "dimensions": { "env": ["prod"], "region": ["eu"] }
        },
        "requirements": [
          { "type": "semver_minimum_version", "config": { "minimum": "2.0.0" } }
        ]
      },
      {
        "name": "Staging allows pre-releases",
        "match": {
          "dimensions": { "env": ["staging"] }
        },
        "requirements": []
      }
    ]
  }
}
```

## Implementation Details

- The `deployment_requirements` field is stored as JSONB on the Application entity
- Strongly typed Go structs exist in `internal/dto/deployment_requirements.go`
- Utility functions for JSON serialization are in `internal/util/deployment_requirements.go`
- Validation logic should be implemented in `internal/validation/deployment_requirements.go`
- OpenAPI schemas are automatically generated from the DTO struct tags

## Rule Evaluation

When a deployment is requested:

1. Load the application's `deployment_requirements`
2. For each rule, check if the target dimension combination matches the rule's `match.dimensions`. A rotating value Launchbay picked is matched like a named one; a refused pick refuses the deploy rather than moving the rotation on
3. If a rule matches, evaluate all requirements in that rule
4. If any requirement refuses the version, or cannot be evaluated (unknown type, pattern that does not compile, `semver_release_only` on an application that is no longer semver), the deploy is refused with an error naming the rule, the requirement and the version, unless it is a forced deploy (below)
5. Multiple rules can match - all matching rules' requirements must be satisfied

Requirements judge a deploy when it is created, against the deploy target as it is at that moment (only `no_downgrade` looks at the target), and never re-judge what is already live: adding a rule leaves running versions alone, but redeploying one the rule now refuses is refused.

## Validation on save

Deployment requirements are validated when saved: unknown types, invalid patterns, a `no_downgrade` compatibility key that is empty or not a string, and `semver_release_only` on an application whose version type is not semver are refused. Changing an application's version type away from semver is refused while a `semver_release_only` requirement depends on it, naming the rules. A prefix change takes effect on the next evaluation.

## Visibility

A version a target's requirements refuse is not an available upgrade for that target, and does not make it behind. The deploy dialog shows such a target as blocked and names the rule. The backend evaluates this and returns it; the frontend does not re-implement the requirement logic. The application detail leaves refused versions out of its available upgrades (and so out of what makes a target behind, and out of MCP's upgrade info), and `POST …/applications/{application_id}/versions/{version_id}/deployment-requirements-check` answers, per deploy target asked about, which requirements refuse the version there.

## Forced deploys

An application has an `allow_forced_deploys` setting, off by default and edited alongside its deployment requirements. When it is on, a deploy request can carry a force with a required reason. A forced deploy sets aside every deployment requirement, including one that cannot be evaluated, and nothing else: an invalid combination, a deploy already in flight, a missing target variable or an unresolvable secret still refuse it.

A deploy is marked forced only when force actually set aside a requirement for it; a force sent with a deploy no requirement refuses is accepted and leaves no mark. A forced deploy records who forced it, the reason, and the names of the rules it broke, and is shown as forced in the deploy history and detail.

Force is available on every channel (UI, API, CLI, MCP). There are no roles yet; when they arrive, forcing becomes a `can-force-deploy` permission.

## Decisions

- **Fail closed.** The first version skipped unknown requirement types for forward compatibility. A guard meant to protect production must not wave deploys through when it cannot make sense of itself, so anything that cannot be evaluated refuses, and save-time validation keeps that from happening in practice.
- **Forcing instead of editing the rule.** Emergencies need a way past a rule that does not weaken it for everyone else. Forcing is opt-in per application and leaves an audit trail (who, why, which rules) because, without roles, the record is the only control.

- **Downgrade compatibility compares only two versions**. `no_downgrade` with a compatibility key compares the current version with the version being deployed, never the versions between them. If `1.0.12` reverts a migration `1.0.11` added and has the same value as `1.0.9`, then going from `1.0.12` to `1.0.9` is allowed. The value describes the state a version expects, not the path to it. Checking the path would also raise a question with no clear answer: which versions count as in between, every published one or only those deployed to the target?
- **A compatibility key that is not required is a hint, not a refusal**. Refusing to save the rule until `version_requirements` makes the key mandatory would tie two independent settings together. Removing the metadata requirement would then have to be refused too, and adding the rule before the metadata requirement would be blocked. The API has no warnings channel, and this nudge did not justify adding one. A version without the value is refused at deploy time anyway, so the requirement still fails closed.

## Difference from version_requirements

| Aspect | version_requirements | deployment_requirements |
|--------|---------------------|------------------------|
| **When evaluated** | Version creation/publish | Deploy creation |
| **Scope** | Global for all versions | Per dimension combination |
| **Purpose** | Ensure version quality | Control where versions can go |
| **Examples** | Semver format, required metadata | Release-only for prod, staging-first |
