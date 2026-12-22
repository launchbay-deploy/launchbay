# Dimension groups

A **dimension group** says where an organization's applications can be deployed. It declares **dimensions**, the axes a deploy can vary along such as `environment` or `region`, the **type** of each, the values each may hold, and **rules** that narrow which combinations of values are allowed. Every application points at one dimension group, and the group's **valid combinations** are that application's deploy targets.

One dimension group serves many applications. Editing it changes the deploy targets of every application on it; pointing one application at a different group is **reassigning** it.

This is the reference for writing one: the document's shape, the three dimension types, the rules, how valid combinations come out of them, and what is refused when. The terms are defined in `backend/CONTEXT.md`, and why dimensions have types is in `adr/dimension-types/dimension-types.md`.

## The document

This is what is sent to create one (`POST /api/v1/organizations/{org_id}/dimension-groups`):

```json
{
  "name": "web-platform",
  "description": "Stages, prod regions and dev previews",
  "config": {
    "dimensions": {
      "environment": ["dev", "staging", "prod"],
      "region": ["eu-west", "us-east"],
      "branch": []
    },
    "dimension_types": { "environment": "fixed", "region": "fixed", "branch": "open" },
    "rules": [
      { "rule_type": "applies", "dimension": "region", "when": { "environment": ["prod"] }, "priority": 0 },
      { "rule_type": "applies", "dimension": "branch", "when": { "environment": ["dev"] }, "priority": 0 }
    ],
    "value_colors": { "environment": { "prod": "amber" } }
  }
}
```

| Field | |
|---|---|
| `name` | Required, at least one character. Names need not be unique, but MCP tools find a group by its exact name, so give each its own. |
| `description` | Required when creating; `""` will do. |
| `config.dimensions` | Required. Each dimension's name and its values, in order. An open dimension lists none: `[]`. See [dimensions and values](#dimensions-and-values). |
| `config.dimension_types` | Each dimension's [type](#dimension-types): `fixed`, `rotating` or `open`. A dimension left out is fixed. |
| `config.rotation_modes` | The rotating dimension's [rotation mode](#rotating-dimensions): `cycle` (the default) or `fill`. |
| `config.rules` | Required; `[]` for none. The [rules](#rules). |
| `config.value_colors` | Optional. The color each value is drawn in. See [value colors](#value-colors). |

Unknown fields are refused. The group as stored, and as every read returns it, has `dimension_types` filled in for every dimension, `value_colors` for every value of every dimension that is not open, and `rotation_modes` when there is a rotating dimension.

## Dimensions and values

**A dimension's name** becomes a template variable, `{{ target.<dimension> }}` in a [step sequence](step-sequences.md#variables), so it may only contain letters, digits and underscores: `cloud_provider`, never `cloud-provider`. Use `lower_snake_case`.

**A value** is a DNS label: lowercase letters, digits and `-`, starting with a letter, ending with a letter or digit, at most 63 characters. `eu-west-1` and `prod` are values; `EU`, `eu_west`, `1a`, `dev ` and `""` are not. Each value is listed once. Values are refused, never rewritten. The same form holds for every type: a fixed or rotating dimension's declared values and an open dimension's values from deploys alike.

**Order counts.** A dimension's values are listed in the order declared, and that order is used: valid combinations come out in it, and a rotating dimension rotates through it.

A group saved before values were held to this form keeps working, its deploys and targets included, but saving it again is refused until every value is changed.

### Dimension types

| Type | Values | Which value a deploy gets |
|---|---|---|
| `fixed` | Declared in `dimensions`. | The one the deploy names. It must name one wherever the dimension [applies](#applies-rules). |
| `rotating` | Declared in `dimensions`. | The one the deploy names, or, when it leaves the dimension out, the one launchbay [picks](#rotating-dimensions). At most one per group. |
| `open` | None declared: `"branch": []`. | Any DNS label the deploy names. See [open dimensions](#open-dimensions). |

The type belongs to the group, so it is the same for every application on it.

### Rotating dimensions

A rotating dimension takes turns: each deploy goes to the next value without the caller choosing. When a deploy leaves the rotating dimension out, launchbay picks a value among **the deploy targets that differ only on this dimension**: the deploy target with each of the dimension's values, in declared order, that is a valid combination. Targets that differ on any other dimension rotate separately, so `prod/eu-west` and `prod/us-east` each have their own rotation.

| `rotation_modes` | Picks |
|---|---|
| `cycle` (the default) | The value after the one whose last deploy succeeded most recently, wrapping round; the first value when none has succeeded. A value whose deploy failed has no newer success, so it is picked again before the rotation moves on. |
| `fill` | The first value, in declared order, whose deploy target is not already running the version being deployed. When every one runs it, the deploy is refused: `nothing to do: every value of "slot" for this target already runs this version`. |

- **Naming a value skips the pick.** It is always allowed, and is how a slot is redeployed deliberately.
- **No pick while one of them is busy.** While a deploy to any of those deploy targets has not finished, leaving the value out is refused, naming the busy deploy; naming a value is not.
- **Nothing to pick** when the dimension does not apply to the target. The target is then judged as it is.
- launchbay only picks the next value. It does not know which slot is live or takes traffic; steps switch traffic.

`POST .../deploys?preflight=true` answers with the picked value in `targets`, without deploying. [Deployment rules](deployment-requirements.md#which-deploy-targets-a-deployment-rule-matches) and [target variable](target-variables.md) entries name rotating values like fixed ones, and are matched against the target with the picked value.

### Open dimensions

An open dimension is for values that cannot be declared ahead of time, such as a preview environment per branch. It declares no values; a deploy names any DNS label.

- **Open values belong to the application.** A value becomes an **active open value** of the application when the first deploy to it is created, whatever that deploy's outcome. Two applications on the same group each have their own.
- **Retiring** an open value (`POST .../applications/{application_id}/open-values/{open_value_id}/retire`) removes its current version and keeps its deploys. It is refused with `409` while a deploy to it has not finished or a [rollout has a deploy target with the value locked](rollouts.md#locked-deploy-targets), and runs nothing against the infrastructure. Deploying to the value again makes it active again. `GET .../applications/{application_id}/open-values` lists them.
- **Any value is valid** wherever the dimension applies, so a deploy to an open value, active or retired, never becomes an invalid combination on its own.
- **Nothing in a dimension group names an open value.** No rule may condition on an open dimension or constrain its values, and no deployment rule or target variable entry may name one: each matches every open value by leaving the dimension out. An applies rule may still be *about* an open dimension, saying where it applies.
- Satellites are the exception: a satellite's targets may name open values, and it then takes only the deploys to those values. See [which satellite runs a step](step-types.md#which-satellite-runs-a-step).

### Value colors

`value_colors` maps a dimension, then a value, to the color it is drawn in wherever the UI shows a deploy target: one of `blue`, `purple`, `amber`, `teal`, `green`, `pink`, `red`, `gray`. A value given none is given one when the group is saved: a value containing `prod` gets `amber`, `stag` `purple`, `canary` `pink`, and `dev`, `test` or `qa` `blue`, when that color is still free in the dimension, and otherwise the next color nothing in the dimension uses. A color for a value the dimension no longer has is dropped. An open dimension has no colors.

## Rules

`config.rules` holds three kinds of rule:

| `rule_type` | Fields | Says |
|---|---|---|
| `applies` | `dimension`, `when` | `dimension` [applies](#applies-rules) only to deploy targets `when` matches. |
| `restrict` | `when`, `then` | Where `when` matches, each dimension in `then` may only take the values listed. |
| `forbid` | `when`, `then` | Where `when` matches, each dimension in `then` may not take the values listed. |

Every rule needs `rule_type`, `when` and `priority`. `priority` is an integer, and has no effect on which combinations are valid: every rule that matches applies, and restrict and forbid only ever take values away. A bare "rule" means one of these; a [deployment rule](deployment-requirements.md#deployment-rules) is an application's, and is always called that.

### Matching `when`

`when` maps dimensions to lists of values. It matches a deploy target when, **for every dimension it names, the target's value matches one entry in the list**. Values for one dimension are alternatives; dimensions are all required. `{}` matches every target.

- **`*` is a wildcard** for any run of characters: `eu-*` matches `eu-west` and `eu-north`.
- **`!` negates.** A list whose entries are all negated matches a value that matches none of them: `["!dev", "!staging"]` matches `prod`. In a list mixing the two, the negated entries are ignored: `["prod", "!dev"]` is the same as `["prod"]`.
- **A dimension the target has no value on never matches**, negated or not: `{ "region": ["!us-east"] }` does not match a target that has no region.

`then` takes exact values, with no wildcards or negation.

### Applies rules

A dimension **applies** to a deploy target when the target has a value on it. A dimension with no applies rule applies everywhere. One with applies rules applies only where at least one of them matches, and elsewhere the deploy target has **no value on it at all**: a deploy there must leave it out, and a step reading it finds nothing (see [below](#reading-a-dimension-that-does-not-apply-everywhere)).

```json
{ "rule_type": "applies", "dimension": "slot", "when": { "environment": ["prod"] }, "priority": 0 }
```

- An applies rule works for a dimension of any type.
- It has no `then`, must name a declared `dimension`, and needs a non-empty `when` on other declared dimensions, none of them open.
- Applies rules may chain, one dimension applying only where another does, but not in a circle: rules making `a` depend on `b` and `b` on `a` are refused.

### What is not checked

Restrict and forbid rules are checked only for naming an open dimension and for not naming a `dimension`. A misspelt dimension in `when` saves and never matches; one in `then`, or a value no dimension declares, saves and does nothing. Check the [valid combinations](#valid-combinations) after saving.

## Valid combinations

A **valid combination** is a deploy target the group permits. They are the product of every fixed and rotating dimension's values, narrowed by the rules: each combination has a value on exactly the dimensions that apply to it, every restrict and forbid rule whose `when` matches must allow it, and so with applies rules combinations differ in which dimensions they have.

An open dimension adds no values to the product. A combination says which open dimensions apply to it, and a deploy to it names a value for each of those: any DNS label.

```
GET /api/v1/organizations/{org_id}/dimension-groups/{dimension_group_id}/all-valid-combinations
```

| Field | |
|---|---|
| `dimensions` | Every dimension, of any type, sorted by name. |
| `combinations` | Each valid combination's values on the fixed and rotating dimensions that apply to it. Ordered by dimension name, then by each dimension's declared values. |
| `open_dimensions` | At the same position as each combination, the open dimensions that apply to it, sorted. |
| `total` | How many combinations there are. |

`POST` to the same path with `{ "filters": { "environment": "prod" } }` answers with `possible_values`: for each dimension, the values a combination with the given values can still take. A filtered dimension shows the value given, an open dimension and a dimension that does not apply show `[]`.

**A deploy target must be a valid combination**, plus a value for each open dimension that applies to it, and nothing else. A deploy to anything else is refused with `400`, saying per dimension what is wrong: a value the group does not declare, a value the rules do not permit beside the others (with the values that would do), `region does not apply to this deploy target`, `region applies to this deploy target and needs a value`, or an open value that is not a DNS label.

### Reading a dimension that does not apply everywhere

A step sequence may read `{{ target.region }}` for any dimension the group declares, but on a deploy target with no region nothing provides it, and the deploy is refused. Say the value is optional where the dimension does not always apply: `{{ target.region|default:"global" }}`, or `{% if target.region %}...{% endif %}`. See [a variable nothing provides is refused](step-sequences.md#a-variable-nothing-provides-is-refused).

## Worked examples

### Regions in prod, branches in dev

The group in [the document](#the-document): `environment` is `dev`, `staging` or `prod`; `region` applies only in prod; `branch` is open and applies only in dev. Its `all-valid-combinations`:

```json
{
  "dimensions": ["branch", "environment", "region"],
  "combinations": [
    { "environment": "dev" },
    { "environment": "staging" },
    { "environment": "prod", "region": "eu-west" },
    { "environment": "prod", "region": "us-east" }
  ],
  "open_dimensions": [["branch"], [], [], []],
  "total": 4
}
```

| Deploy target | |
|---|---|
| `{ "environment": "dev", "branch": "feature-login" }` | Deploys. `feature-login` becomes an active open value of the application. |
| `{ "environment": "staging" }` | Deploys. |
| `{ "environment": "prod", "region": "us-east" }` | Deploys. |
| `{ "environment": "dev" }` | Refused: `branch applies to this deploy target and needs a value`. |
| `{ "environment": "dev", "branch": "Feature/Login" }` | Refused: not a DNS label. |
| `{ "environment": "staging", "region": "eu-west" }` | Refused: `region does not apply to this deploy target`. |
| `{ "environment": "prod" }` | Refused: `region applies to this deploy target and needs a value`. |

A deployment rule naming `environment: [prod]` applies to both prod regions; one naming `branch` is refused, since branch is open. A step reading `{{ target.branch }}` without a default refuses every staging and prod deploy.

### A rotating dimension in prod

Two slots that take turns in prod, and no staging in `us-east`:

```json
{
  "name": "blue-green",
  "description": "",
  "config": {
    "dimensions": {
      "environment": ["staging", "prod"],
      "region": ["eu-west", "us-east"],
      "slot": ["blue", "green"]
    },
    "dimension_types": { "slot": "rotating" },
    "rotation_modes": { "slot": "cycle" },
    "rules": [
      { "rule_type": "applies", "dimension": "slot", "when": { "environment": ["prod"] }, "priority": 0 },
      { "rule_type": "forbid", "when": { "environment": ["staging"] }, "then": { "region": ["us-east"] }, "priority": 0 }
    ]
  }
}
```

`environment` and `region` are left out of `dimension_types`, so they are fixed. The valid combinations:

```json
[
  { "environment": "staging", "region": "eu-west" },
  { "environment": "prod", "region": "eu-west", "slot": "blue" },
  { "environment": "prod", "region": "eu-west", "slot": "green" },
  { "environment": "prod", "region": "us-east", "slot": "blue" },
  { "environment": "prod", "region": "us-east", "slot": "green" }
]
```

Deploying with the target `{ "environment": "prod", "region": "eu-west" }`, slot left out, goes to `blue` first, and once that succeeds to `green`, then `blue` again. If the `green` deploy fails, the next one goes to `green` again. `us-east` keeps its own turn. While the deploy to `eu-west/blue` is still running, another to `eu-west` without a slot is refused; one naming `"slot": "green"` goes ahead. With `"rotation_modes": { "slot": "fill" }`, deploying version `2.0.0` goes to the first slot not yet running it: `blue`, then, once that has succeeded, `green`. A third deploy of `2.0.0` there is refused with `nothing to do`.

## Changing a dimension group

`PUT .../dimension-groups/{dimension_group_id}` takes `name`, `description` and `config`, each optional. An empty `name` or `description` counts as omitted, so a description cannot be cleared.

**`config` replaces the whole config.** Start from what `GET` returns and send all of it back: left out, `dimension_types` makes every dimension fixed, `rotation_modes` makes rotation `cycle`, and `value_colors` gives every value a suggested color again.

### What an edit changes

The edit applies to every application on the group at once. Nothing an application has is changed or removed: no deploy, current version, deployment rule, target variable or step sequence. Whatever the new config does not permit is left behind:

- **Deploys to a target the group no longer permits become invalid combinations**: after removing a value or a dimension, adding a rule, removing an applies rule (a target that left the dimension out now needs it), or **adding a dimension**, which every earlier deploy to a target it applies to has no value on. Nothing can deploy to an invalid combination again, or replace what is live there. They stay in the deploy history until deleted from the application's **Settings** tab, or with `DELETE .../applications/{application_id}/invalid-deploys` (`GET` counts them). That permanently removes the application's finished deploys to invalid combinations, with their steps, satellite jobs, logs and current-version rows, never a version, and is refused with `409` if the group changes meanwhile.
- **Deployment rules and target variable entries** naming a dimension or value that is gone are kept, match nothing, and are refused on their next save. See [deployment requirements](deployment-requirements.md#what-is-refused-and-when) and [target variables](target-variables.md#after-the-dimension-group-changes).
- **A step sequence reading `target.<dimension>`** for a dimension that is gone refuses deploys until it is changed.
- **A target newly made valid** can be one where two target variable entries tie; deploys there are refused until that is fixed.

### Changing a dimension's type

| Change | |
|---|---|
| Fixed ↔ rotating | Free: both declare their values. |
| Fixed → open | Send the dimension with `[]` and type `open`. Refused with `409` while anything names one of its values: a rule in the new config, or a target variable entry, deploy freeze or deployment rule of any application on the group. Satellites do not block it. Every value an application has deployed to becomes an active open value of that application, as it is: a value that is not a DNS label can still be deployed to again by that application, and no other. |
| Open → fixed or rotating | Needs the values listed (`dimension "branch" is being made fixed, so it needs its values listed`). Refused with `409` while any application on the group has an active open value on it: retire them first. Deploys to retired values the list leaves out become invalid combinations. |
| A new dimension | Any type. |

A `409` lists every blocker, each in `errors` with a `message` and a `location`:

```json
{
  "status": 409,
  "detail": "\"branch\" cannot be made open while something names one of its values; change or remove each of these first",
  "errors": [
    { "message": "rule 2 names values of \"branch\"", "location": "config.rules[1]" },
    { "message": "web: target variable \"server\" entry 1 names values of \"branch\"", "location": "applications.web.target_variables.server[1]" },
    { "message": "web: deployment requirement rule 1 (\"releases on main\") names values of \"branch\"", "location": "applications.web.deployment_requirements.rules[0]" }
  ]
}
```

### Deleting

`DELETE .../dimension-groups/{dimension_group_id}` deletes the group. A group any application is on cannot be deleted: it is refused with `409`, naming the applications. Reassign them first.

## Reassigning an application

Reassigning points one application at a different dimension group of the same organization. It changes which deploy targets are valid combinations for that application and nothing else, so whatever the new group does not permit becomes an invalid combination; reassigning back makes it valid again. In the UI it is on the application's **Settings** page. An application update does not take a dimension group; this is the only way to change it.

**Preview first:**

```
GET .../applications/{application_id}/reassign-preview?dimension_group_id={dimension_group_id}
```

It changes nothing, and lists only what the reassign would cause, not what is already broken under the current group:

| Field | |
|---|---|
| `unchanged` | The application is already on this group; everything else is empty. |
| `invalid_deploy_count`, `invalid_combinations` | Deploys that would become invalid combinations, and their distinct targets. |
| `invalid_live_versions` | Targets with a live version that would become invalid combinations: `dimensions` and `version`. |
| `deployment_rules` | Deployment rules naming a dimension or value the new group does not declare: `index` (from 0), `name`, `reason`. |
| `deploy_freezes` | [Deploy freezes](deployment-requirements.md#deploy-freezes) naming one, which stop freezing what they name there: `id`, `freeze_reason`, `reason`. |
| `target_variables` | Target variable entries naming one: `name`, `entry` (from 1), `secret` for a secret entry, `reason`. |
| `step_sequence_references` | Reads of `target.<dimension>` the new group leaves undefined: `reference`, `location`, `reason`. Deploys are refused until they are changed. |
| `blocking_deploys` | Deploys that have not finished. Reassigning is refused while there are any. |

**Then reassign:** `POST .../applications/{application_id}/reassign-dimension-group` with `{ "dimension_group_id": "..." }`. **It changes the application, so it takes the application's ETag** (from `GET .../applications/{application_id}`) as `If-Match`, not the group's, and answers with the application and its new `ETag`. It is refused with `409` while the application has a deploy that is pending, accepted, running or cancelling, and with `404` for a group of another organization.

Paths here start with `/api/v1/organizations/{org_id}/application-groups/{app_group_id}`.

## Saving, over REST and MCP

At `/api/v1/organizations/{org_id}/dimension-groups`:

| | |
|---|---|
| `GET`, `GET /{dimension_group_id}` | The list (each entry with an `etag` field), or one group with its config and an `ETag` header. |
| `POST` | Creates one. `201`, with its `ETag`. |
| `PUT /{dimension_group_id}` | Changes one, as [above](#changing-a-dimension-group). |
| `DELETE /{dimension_group_id}` | Deletes one. `204`. |
| `GET`, `POST /{dimension_group_id}/all-valid-combinations` | The [valid combinations](#valid-combinations), or the values left given some. |

`PUT` and `DELETE` require `If-Match` with the ETag last read: without it they are refused with `428`, and when the group has changed since, with `412`; read it again and reapply the change. The ETag covers `name`, `description` and `config`. `?dry_run=true` on `POST`, `PUT`, `DELETE` and the reassign runs every check and keeps nothing. A dry-run `POST` answers with an `id` that was never stored.

Over MCP, `list_dimension_groups` and `get_dimension_group` read, and `create_dimension_group`, `update_dimension_group` and `delete_dimension_group` write, with `etag` and `dry_run` as inputs where REST takes `If-Match` and `?dry_run=true`. A group is named by its ID or exact name. `update_dimension_group`'s `config`, like `PUT`'s, replaces the whole config. `preview_reassign_dimension_group` previews a reassign and `reassign_dimension_group` does it, with the `etag` from `get_application`. A dry-run create returns no `id` or `etag`. The writes need the `configure` scope. See [MCP](mcp.md).

## What is refused, and when

| | |
|---|---|
| **When the group is saved** | `422` when the body does not fit the schema: an unknown field, a missing `name`, `description` (on create), `config`, `dimensions`, `rules`, or a rule's `rule_type`, `when` or `priority`, or a `rule_type` that is not one of the three. Then `400`, naming the problems of the first kind found, in this order: **names** that are not letters, digits and underscores; **types**: an unknown type, a type for a dimension the group does not have, an unknown rotation mode or one for a dimension that is not rotating, more than one rotating dimension, an open dimension with values or colors; **values**: not a DNS label, or listed twice; **colors**: not in the palette, or for a dimension the group does not have; **rules**: an applies rule without a `dimension`, with a `then`, with no `when`, about or conditioned on a dimension that does not exist or on its own dimension; a restrict or forbid rule naming a `dimension`; any rule naming an open dimension in `when` or `then`; applies rules depending on each other in a circle. A message names its rule from 1: `rule 2: ...`. |
| **When an edit changes a dimension's type** | `409` with every blocker for making a dimension open while something names its values, or making it fixed or rotating while an application has an active open value on it; `400` for making it fixed or rotating without values. |
| **When the group is deleted** | Refused while an application is on it (`409`, naming them). |
| **When a deploy is created** | `400` for a target that is not a valid combination plus a DNS-label value for each open dimension that applies; for leaving out a rotating value while a deploy to a deploy target differing only on it has not finished; and for `fill` with nothing to do. |
| **When an application is reassigned** | `409` while it has a deploy that has not finished, or a rollout has one of its deploy targets locked. |
| **When an open value is retired** | `409` while a deploy to it has not finished, or a rollout has a deploy target with the value locked. |
| **Never** | Editing a group or reassigning an application never changes or removes a deploy, current version, deployment rule, target variable or step sequence, and is never refused over them, except as type changes above. What they strand is left, and refused on its own next save or deploy. |

## Troubleshooting

| What you see | What it usually means |
|---|---|
| `dimension names may only contain letters, digits and underscores` | A dimension named with a dash or a dot. Use `cloud_provider`. |
| `a dimension value must be a DNS label` | A value with capitals, an underscore, a space, a leading digit, or an empty string. Use `eu-west`, `v2`. |
| Saving a group that saved before is refused, naming a value | It was saved before values were held to the DNS label form. Rename the value. |
| Every dimension became fixed, or colors reshuffled, after an edit | The `PUT` left out `dimension_types` or `value_colors`. Send back the whole config `GET` returned. |
| `dimension "branch" is open, so nothing can name one of its values` | A rule, deployment rule or target variable entry names an open dimension. Leave it out to match every value; to say where it applies, use an applies rule about it. |
| A restrict or forbid rule changes nothing | A misspelt dimension or value, a `then` written with `*` or `!` (exact only there), or a `when` on a dimension the targets have no value on. Check `all-valid-combinations`. |
| `... applies to this deploy target and needs a value` | The target leaves out a dimension an applies rule says it has. |
| `... does not apply to this deploy target` | The target names a dimension its other values say it does not have. Leave it out. |
| A deploy is refused naming `target.<dimension>` | The step sequence reads a dimension this target has no value on, or one the group no longer declares. Use `\|default:""`, or change the step sequence. |
| `cannot pick a value of "slot" while ...` | A deploy to another value of that rotating dimension, on an otherwise identical deploy target, has not finished. Wait, or name the value. |
| `nothing to do: every value of "slot" ...` | `fill` mode, and every slot already runs this version. Name a slot to redeploy it. |
| A `409` when making a dimension open or fixed | Something names its values, or an application has active open values on it. The `errors` list each with where it is. |
| Deploys show as invalid combinations after an edit | A value, dimension or rule changed, or a dimension was added. Reassign or edit back to make them valid, or delete them from the application's **Settings** tab. |
| Deleting a group answers `409` | An application is still on it; the message names it. Reassign it first. |
| `412` on saving | Someone changed the group, or for a reassign the application, since you read it. Read it again and reapply the change. |
