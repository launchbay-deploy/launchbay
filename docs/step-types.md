# Step types

A step in a [step sequence](step-sequences.md) names a **step type** with its `type`. The built-in `stdlib.*` types run inside LaunchBay itself. Every other type comes from the organization's **step type registry**: a step type there wraps a container image or a Kubernetes pod, declares the inputs a step gives it, and runs on a satellite. A step uses one by setting `type` to the step type's name.

This is the reference for writing one: the document's shape, which version a step runs, how a step's inputs reach the container, and what is refused when.

## The document

This is what is sent to create one (`POST .../step-type-registry`):

```json
{
  "name": "custom.migrate-db",
  "version": "1",
  "type": "RunDockerContainerV1",
  "entrySpec": {
    "inputDefinition": [
      { "name": "database_url", "type": "string", "required": true, "renderable": false }
    ],
    "spec": {
      "type": "RunDockerContainerV1",
      "dockerImage": "ghcr.io/acme/migrate:1.4.2"
    }
  }
}
```

| Field | |
|---|---|
| `name` | What a step writes as its `type`. 1 to 255 characters. |
| `version` | 1 to 50 characters. See [name and version](#name-and-version). |
| `type` | The implementation: `RunDockerContainerV1`, `RunKubernetesPodV1` or `RunArgoWorkflowV1`. It decides how the step runs. |
| `entrySpec.inputDefinition` | The [inputs](#inputs) a step gives it. |
| `entrySpec.spec` | The implementation's own settings, with `type` repeated inside it. Keep the two equal: the top-level `type` decides how the step runs, and a mismatch is not refused. |

Do not name a step type `stdlib.<anything>`. It is not refused, but a step naming a stdlib type always runs the stdlib one.

## Name and version

A name may have several versions, and a name and version pair is unique in the organization: registering one that exists is refused. A step names only the step type, never a version.

> **Today a name can only usefully have one version.** See [several versions of one name](#several-versions-of-one-name-break-every-step-sequence-using-it).

**Which version runs.** The one that sorts highest by this rule: two versions compare as integers when both parse as integers (`7`, `10`, `007`, `-1`), and otherwise as strings, byte by byte. So:

| Versions | Runs | Why |
|---|---|---|
| `9`, `10` | `10` | Both integers. |
| `v9`, `v10` | `v9` | Strings: `9` sorts after `1`. |
| `1.9.0`, `1.10.0` | `1.9.0` | Strings, as above. Versions are not semver. |
| `10`, `v2` | `v2` | Strings: `v` sorts after `1`. |

Mixing integers with anything else has no consistent order at all once there are three or more versions (`9` < `10` as integers, `10` < `10a` < `9` as strings), and which one runs is then undefined. **Use plain integers: `1`, `2`, `3`**, without signs or leading zeros (`7` and `007` are equal, and either may run).

**Versions are looked up when the step runs**, not when the step sequence is saved or the deploy created. Every step dispatched from then on, including the remaining steps of a deploy already in progress, uses:

- the new version, once a higher one is registered;
- the edited definition, once a version is edited in place;
- the next highest version, once the highest is deleted. With none left, the step fails with `step type not found`.

**What can change.** An edit replaces the whole `inputDefinition` and `spec` of one version, and nothing else: `name`, `version` and `type` cannot be changed. To change them, register a new step type and delete the old one.

## Implementations

### RunDockerContainerV1

Runs `docker run --rm` on a satellite with the `docker` capability.

| `spec` | |
|---|---|
| `dockerImage` | Required. The image. |
| `dockerEntrypoint` | Optional list. The first element becomes `--entrypoint`; the rest go before the command. |
| `dockerCommand` | Optional list. The arguments after the image. |
| `timeout` | Optional. Seconds the step may run. Omitted or `0` means the satellite's default of 5 minutes. |

The arguments are passed to Docker as they are, never through a shell, so `$NAME` in `dockerCommand` is not expanded. To use an input in a command, run a shell in the container: `"dockerEntrypoint": ["sh", "-c"], "dockerCommand": ["migrate --url \"$DATABASE_URL\" up"]`.

### RunKubernetesPodV1

Creates a pod and streams its logs, on a satellite with the `kubernetespod` capability.

| `spec` | |
|---|---|
| `podSpec` | Required. A Kubernetes `PodSpec`; any valid field works. It must have at least one entry in `containers`. |
| `podMetadata` | Required. Kubernetes `ObjectMeta`. `namespace` is where the pod is created (`default` when unset); `name` defaults to one LaunchBay generates. |
| `skipPodDeletion` | `Never` (the default) deletes the pod when it finishes, `Always` keeps it, `OnFailure` keeps it only when it fails. |
| `timeout` | As for Docker. |

LaunchBay sets `restartPolicy: Never`, names a container with no name `main`, and adds the labels `app.kubernetes.io/managed-by: launchbay` and `launchbay.io/job-id`.

### RunArgoWorkflowV1

`workflowSpec` and `workflowMetadata`. **Registration accepts it, but a step of this type cannot run**: it fails with `unsupported step type implementation: RunArgoWorkflowV1`.

### Which satellite runs a step

When the step runs, LaunchBay picks the first satellite of the organization that is active, has the step's capability (`docker` or `kubernetespod`; a satellite that declares no capabilities counts as having all), and whose targets match the deploy target: for each dimension the satellite names, the deploy target's value must match one of the satellite's values, and a dimension the satellite does not name matches anything. With no such satellite the step is retried for a while and then fails, saying which capability and targets it needed.

## Inputs

```json
{ "name": "tool_version", "type": "string", "required": false, "defaultValue": "1.4.2", "renderable": true }
```

| Field | |
|---|---|
| `name` | The key a step sets in its `spec`. Letters, digits and underscores only: see [naming](#naming-inputs). |
| `type` | `string`, `bool` or `number`. A step's value must be that JSON type. |
| `required` | Whether a step must set it. |
| `defaultValue` | Used only when rendering the step type's spec, and only for a `renderable` input. See [what a default does](#what-a-default-does). |
| `renderable` | Whether the input is meant to be used in the step type's own `spec` as `{{ name }}`. |
| `kind` | Absent, or `secret` for an input that holds a secret. |

Over the REST API every field the schema shows is required, `renderable` included: send `"renderable": false` rather than leaving it out.

**Refused at registration:**

- a `type` other than `string`, `bool` or `number`;
- an input that is not `required` and has no `defaultValue`, unless it is `kind: secret`;
- a `kind` other than `secret`;
- a `kind: secret` input whose `type` is not `string`, or that has a `defaultValue`.

Nothing else about inputs is checked when a step type is registered: not the names, not duplicates, not whether a default matches the input's `type`.

### Naming inputs

Use `lower_snake_case`. Each key a step sets becomes an environment variable and a template variable, and a key that is not letters, digits and underscores fails the step when it runs (`variable names may only contain letters, digits and underscores`). Keys are only upper-cased, never otherwise changed: `dbHost` arrives as `DBHOST`, `db_host` as `DB_HOST`.

### What a step sequence is checked against

When a step sequence is saved, and again when a deploy is created, each step's `spec` is checked against its step type's inputs: every `required` input must be present, and every value must be of the input's JSON type. **Keys the step type does not declare are allowed**, and are passed on like any other. A `number` input must hold a JSON number, so it cannot be filled from a template variable, which is always a string; use a `string` input for that.

## How inputs reach the container

A step's `spec` is first rendered against the deploy's [template variables](step-sequences.md#variables) (`{{ target.environment }}`, `{{ vars.db_host }}` and so on). What that produces is used twice: as the container's environment, and as the variables the step type's own `spec` is rendered with.

### As environment variables

**Every key in the step's `spec` becomes an environment variable**, upper-cased, with its rendered value: the declared inputs and any undeclared key alike. For Docker these are the container's environment; for a pod they are appended to the `env` of every entry in `containers` (not `initContainers`), after any `env` the step type sets.

Only keys the step sets arrive. **A `defaultValue` never becomes an environment variable**: an input the step leaves out is simply absent from the environment.

Values are formatted as:

| JSON value | Arrives as |
|---|---|
| string | itself |
| `true`, `false` | `true`, `false` |
| number | six decimal places: `3` arrives as `3.000000`, `1.5` as `1.500000` |
| list or object | Go's internal formatting (`[a b]`, `map[k:v]`), not JSON |

So a port, a count or anything else the container parses as text is better declared as a `string` input. Do not pass lists or objects.

### In the step type's spec

The step type's own `spec` is rendered with [pongo2](https://github.com/flosch/pongo2) once the step's `spec` is, in the same way as a step sequence (values inserted as they are, nothing escaped, only string values are templates, keys are not). The variables are **plain names**, not namespaces:

- every key the step's `spec` sets, by its name, with its rendered value: `{{ tool_version }}`;
- a `renderable` input the step leaves out, as its `defaultValue`.

The namespaces (`target`, `version`, `deploy`, `vars`, `secrets`) are not available here. To use a deploy's value in a step type's spec, declare an input and have the step pass it: `"tool_version": "{{ version.metadata.tool_version }}"`.

Unlike a step sequence, a name nothing provides is not refused: it renders as an empty string, and the image `ghcr.io/acme/migrate:{{ tag }}` becomes `ghcr.io/acme/migrate:`. Give every input a template uses either `required: true` or a `defaultValue` and `renderable: true`. A number renders with six decimals and a bool as `True` or `False`, so template only `string` inputs. Only string fields can hold a template: `timeout` must be a number, and cannot be one.

In practice `renderable` decides only whether the default is used: any key the step sets can be read as `{{ name }}`, renderable or not. Mark an input `renderable` when the spec uses it, all the same.

### What a default does

A `defaultValue` is used in one place: rendering the step type's spec, for a `renderable` input the step leaves out. A non-required input that is not renderable must still have one, and it is then never used anywhere.

### Secrets

An input that holds a secret is declared `kind: secret`:

```json
{ "name": "db_password", "type": "string", "required": true, "renderable": false, "kind": "secret" }
```

A step must fill it with a [secret reference](step-sequences.md#secrets), `{{ secrets.DB_PASSWORD }}`, possibly composed into a longer string, or a secret-valued [target variable](target-variables.md#secret-entries). A literal is refused when the step sequence is saved. See [secret inputs on a step type](step-sequences.md#secret-inputs-on-a-step-type).

When the deploy is created, each reference is pinned and becomes a placeholder token. The satellite resolves the token, but **only inside environment variable values**: Docker's environment, and the `env` values of a pod's containers and init containers. Anywhere else, such as the image, the command or a pod's arguments, the token stays as it is. So:

- **Let a secret reach the container as its environment variable.** Do not mark a secret input `renderable` or write it into the spec as `{{ db_password }}`: the container would get the placeholder token, not the value.
- **Do not write `{{ secrets.NAME }}` in a step type's spec.** A deploy pins only the names its application's step sequence references, so the step fails with `step references secrets that were not pinned when the deploy was created`. Declare a `kind: secret` input instead.

The satellite masks every resolved value in what the step writes to the deploy log, as `***`, by exact match.

## A worked example

A step type that runs a migration tool, whose image tag defaults to `1.4.2`:

```json
{
  "name": "custom.migrate-db",
  "version": "1",
  "type": "RunDockerContainerV1",
  "entrySpec": {
    "inputDefinition": [
      { "name": "database_url", "type": "string", "required": true, "renderable": false },
      { "name": "db_password", "type": "string", "required": true, "renderable": false, "kind": "secret" },
      { "name": "tool_version", "type": "string", "required": false, "defaultValue": "1.4.2", "renderable": true }
    ],
    "spec": {
      "type": "RunDockerContainerV1",
      "dockerImage": "ghcr.io/acme/migrate:{{ tool_version }}",
      "dockerEntrypoint": ["sh", "-c"],
      "dockerCommand": ["migrate --url \"$DATABASE_URL\" --password \"$DB_PASSWORD\" up"],
      "timeout": 600
    }
  }
}
```

A step in the application's step sequence that uses it:

```json
{
  "name": "migrate the database",
  "type": "custom.migrate-db",
  "spec": {
    "database_url": "postgres://app@{{ vars.db_host }}/app",
    "db_password": "{{ secrets.DB_PASSWORD }}"
  }
}
```

The satellite runs `ghcr.io/acme/migrate:1.4.2` with `DATABASE_URL` set to the URL for the deploy target and `DB_PASSWORD` to the secret's value. `TOOL_VERSION` is not set, since the step does not set it. Adding `"tool_version": "1.5.0"` to the step runs `migrate:1.5.0` and sets `TOOL_VERSION=1.5.0`.

The same as a pod, with the input read from the environment:

```json
"spec": {
  "type": "RunKubernetesPodV1",
  "podMetadata": { "namespace": "deploy-jobs" },
  "podSpec": {
    "serviceAccountName": "migrator",
    "containers": [{
      "name": "migrate",
      "image": "ghcr.io/acme/migrate:{{ tool_version }}",
      "command": ["sh", "-c", "migrate --url \"$DATABASE_URL\" --password \"$DB_PASSWORD\" up"]
    }]
  },
  "skipPodDeletion": "OnFailure",
  "timeout": 600
}
```

## Registering, editing and deleting

In the UI, on the **Step Types** page. Over REST, at `/api/v1/organizations/{org_id}/step-type-registry`:

| | |
|---|---|
| `POST` | Registers a version. `201`, with its `ETag`. |
| `GET`, `GET /{id}` | The list (each entry has an `etag` field), or one version with an `ETag` header. |
| `PUT /{id}` | Takes `{ "entrySpec": { "inputDefinition": [...], "spec": {...} } }` and replaces both. |
| `DELETE /{id}` | Deletes one version. |

`PUT` and `DELETE` require `If-Match` with the ETag last read: without it they are refused with `428`, and with one the step type has changed since, with `412`. `?dry_run=true` on `POST`, `PUT` or `DELETE` runs every check and keeps nothing. A dry-run `POST` answers with an `id` that was never stored.

Over MCP, `list_step_types`, `get_step_type`, `register_step_type`, `update_step_type` and `delete_step_type` do the same, with `etag` and `dry_run` as inputs; changing anything needs the `configure` scope. See [MCP](mcp.md).

## What does not work yet

### Several versions of one name break every step sequence using it

Each version is added to the step sequence schema separately, and a step must match exactly one entry there. Once a name has two versions, a step of that type matches both, so **saving any step sequence that uses it is refused, and so is creating a deploy of any application whose step sequence does**. Deleting back down to one version makes them work again.

Until that changes, change a step type by editing its one version in place, or by registering it under a new name and changing the step sequences over.

### RunArgoWorkflowV1 does not run

See [RunArgoWorkflowV1](#runargoworkflowv1).

## When things are checked

| | |
|---|---|
| **When you register or edit** | Over REST, the request is checked against the schema: `spec` must match its implementation's (unknown fields, a missing `dockerImage`, `podSpec` or `podMetadata`, or a negative `timeout` are refused). Then the [input rules](#inputs), and that the name and version are new. |
| **When a step sequence is saved** | The step's `type` must be a registered name, its `spec` must set every `required` input with values of the right JSON type, and `kind: secret` inputs must hold a secret reference. |
| **When a deploy is created** | The same schema check, against the step types as they are then. A step type deleted, or edited to require a new input, since the step sequence was saved refuses the deploy here. |
| **When the step runs** | The version is chosen, the step's `spec` and then the step type's `spec` are rendered, and a satellite is picked. A key that is not a valid variable name, a template that does not parse, a secret reference the deploy did not pin, no step type left by that name, an Argo step type, or no matching satellite fails the step here. |

## Troubleshooting

| What you see | What it usually means |
|---|---|
| Saving a step sequence, or a deploy, is refused with `valid against schemas at indexes ...` | The step type has more than one version. See [above](#several-versions-of-one-name-break-every-step-sequence-using-it). |
| An image or command has a gap where a value should be | The template names an input the step did not set and that has no default, or names a namespace (`{{ target.x }}`), which does not exist here. |
| A number arrives as `3.000000` | Numbers are formatted with six decimals. Use a `string` input. |
| An input with a default is missing from the environment | Defaults are not environment variables. |
| The container sees an opaque token instead of a secret | The secret was rendered into the spec rather than passed as an environment variable. |
| `variable names may only contain letters, digits and underscores` | A key in the step's `spec` has a dash or a dot in it. |
| The step waits for a satellite and then fails | No active satellite has the capability and matches the deploy target. |
