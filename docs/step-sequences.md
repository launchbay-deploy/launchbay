# Step sequences

A **step sequence** is the document that says what happens when an application is deployed. Each application has one. It is stored on the application and edited from the application's **Step sequence** page.

A new application starts with an example step sequence, one step that waits a second, so it can be deployed straight away; replace it with your own. An application created before that has none until one is saved, and a deploy of it is refused when it is created.

This is the reference for writing one: the document's shape, what runs when, and what you may write inside a step.

## The document

```json
{
  "type": "StepSequence/v1",
  "name": "api-gateway-deploy",
  "spec": {
    "deploy": {
      "artifacts": [{ "name": "api_gateway_jar" }],
      "hooks": {
        "execute": {
          "steps": [
            {
              "name": "roll out",
              "type": "custom.kubectl-apply",
              "spec": {
                "image": "{{ version.name }}",
                "namespace": "{{ target.environment }}"
              }
            }
          ]
        }
      }
    }
  }
}
```

`type`, `name` and `spec` are all required, and `type` must be exactly `StepSequence/v1`.

Under `spec` there are two operations, at least one of which must be present:

| | |
|---|---|
| `deploy` | Runs when a version is deployed to a target. Takes `artifacts`, `hooks` and `inputs` (see [Inputs](#inputs-are-not-implemented-yet)). |
| `undeploy` | Runs when a deployment is removed. Takes `hooks`, with only `execute`. |

> **Unknown fields are ignored, not refused.** Nothing rejects a misspelling, so `hoooks` saves cleanly and produces a deploy with no steps in it. If a deploy does nothing, check your spelling first.

## Hooks

A hook is a named list of steps. Deploy has four:

| Hook | When it runs |
|---|---|
| `pre` | First. |
| `execute` | After `pre` succeeds. The main work. |
| `post` | After `execute` succeeds. |
| `onFailure` | When any step in any of the three fails. |

They always run in that order, and a hook with no steps is skipped. A failing step stops the deploy: the remaining steps and hooks do not run, `onFailure` runs instead, and the deploy ends as failed. A step that fails inside `onFailure` does not re-enter it.

Undeploy has only `execute`.

## Steps

```json
{
  "name": "wait for the rollout",
  "type": "stdlib.wait",
  "spec": { "waitTimeSecs": 30 }
}
```

| Field | |
|---|---|
| `name` | What the step is called in the deploy log. |
| `type` | Which step type runs it: a stdlib type, or one from your step type registry. |
| `spec` | The step type's own parameters. |
| `if` | **Not evaluated.** See [What does not work yet](#what-does-not-work-yet). |

### Built-in step types

These run inside LaunchBay itself, not on a satellite.

| Type | `spec` |
|---|---|
| `stdlib.log` | `message` — a line written to the deploy log. |
| `stdlib.wait` | `waitTimeSecs` — seconds to wait. |
| `stdlib.githubactions` | `connection_name`, `repo`, `ref`, `action_path`, and optionally `action_input`. Starts a workflow and waits for it. |

### Step types from the registry

Everything else comes from your organization's **step type registry**, where a step type wraps a container image or a Kubernetes pod. A step's `spec` supplies that type's declared inputs, and every key in `spec` also arrives in the container as an upper-cased environment variable: `namespace` becomes `NAMESPACE`.

A step type's inputs are not the same thing as `spec.deploy.inputs` below. Those work; these do not.

## Variables

A step's `spec` is rendered with [pongo2](https://github.com/flosch/pongo2) (Django/Jinja2-style) before the step runs, against a set of template variables assembled when the deploy is created.

```
{{ version.name }}
{{ target.environment }}
{{ version.metadata.git_sha|default:"unknown" }}
{% if deploy.previous_version %}--from {{ deploy.previous_version }}{% endif %}
```

### What is available

Every template variable lives under a namespace that says where it came from. Nothing you name yourself (a dimension, a metadata key, an artifact, a target variable) is a top-level name, so no two sources can collide.

| Variable | Always present | |
|---|---|---|
| `target.<dimension>` | Yes | The deploy target's value for each dimension: a deploy targeting `{"environment": "production"}` gives you `{{ target.environment }}`. |
| `version.name` | Yes | The version being deployed, e.g. `1.0.0`. |
| `version.metadata.<key>` | No | Metadata attached to the version, by top-level key. A value that is an object is read further in: `{{ version.metadata.build.number }}`. |
| `version.artifacts.<name>.url` | No | A download URL, for each artifact named in `spec.deploy.artifacts` that the version has, ready, when artifact storage is configured. |
| `deploy.previous_version` | Yes | The version currently deployed to the same target. Empty on the first deploy there. |
| `deploy.deployed_by` | Yes | The username of the user who started the deploy. Empty when an API key or a trigger did. |
| `vars.<name>` | No | The application's [target variables](#target-variables), resolved for the deploy target. |
| `secrets.<NAME>` | | A [secret](#secrets). Not a variable, but written like one. |

`inputs` is reserved for step sequence inputs, which [are not implemented yet](#inputs-are-not-implemented-yet).

Since each source has its own namespace, a dimension, metadata key or artifact may be called anything that is otherwise a valid name, including `version`, `vars` or `artifacts`: `{{ target.version }}` and `{{ version.metadata.vars }}` are as good as any other.

That is the whole set. There is no deploy id, application name, organization name or timestamp, and no `gitCommit`. Anything else you want has to be attached to the version as metadata.

A [registry step type's](#step-types-from-the-registry) own spec is rendered separately, against its inputs and the step's `spec` keys, by their plain names (`{{ tag }}`). None of the namespaces above apply there.

### A variable nothing provides is refused

A reference to a template variable that nothing provides does not render as an empty string: the step sequence, or the deploy, is refused, naming the variable, the step it is in, and where a value of that namespace comes from. What can be known when the step sequence is saved is refused then:

| Refused when you save | |
|---|---|
| a name under no namespace, `{{ git_sha }}` | Every variable is under `target`, `version`, `deploy`, `vars` or `secrets`. A dimension's name on its own is pointed at `target.<name>`. |
| `{{ inputs.x }}` | `inputs` is reserved; see [inputs](#inputs-are-not-implemented-yet). |
| `{{ target.zone }}` | The application's dimension group has no dimension `zone`. |
| `{{ vars.db_host }}` | The application declares no target variable `db_host`. |
| `{{ secrets.DB_PASSWORD }}` | No scope visible from the application holds a secret by that name. |
| `{{ version.sha }}`, `{{ deploy.who }}` | `version` has only `name`, `metadata` and `artifacts`; `deploy` only `previous_version` and `deployed_by`. |
| `{{ version.artifacts.app.url }}` | `spec.deploy.artifacts` does not list `app`, so it can never have a URL. |

What depends on the version is refused **when the deploy is created**, before anything is written or any step runs, and the message names the version too:

- `{{ version.metadata.provider }}` when the version has no metadata key `provider`, or `{{ version.metadata.build.number }}` when `build` has no `number`.
- `{{ version.artifacts.app.url }}` when the version has no URL for `app`: it has no artifact of that name, the artifact is not ready, or artifact storage is not configured.

Deploy creation also checks everything the save does, against the deploy target it is for, so a step sequence saved before this was enforced, or broken since, is caught before any step runs. There is no setting to turn this off.

**Saying a variable is optional.** A reference the template itself says may be missing is never refused:

```
{{ version.metadata.git_sha|default:"unknown" }}      a default filter (or default_if_none)
{% if version.metadata.canary %}--canary{% endif %}   a name inside a tag: absence is meaningful there
{% if version.metadata.flag %}--flag={{ version.metadata.flag }}{% endif %}
```

The last line reads `flag` outside the tag too; that is allowed because it sits inside an `{% if %}` (or `{% elif %}`) branch whose condition tests the same name, so it is only rendered where the condition found it. That covers the name tested, not what is inside it (`{% if version.metadata.build %}` does not make `version.metadata.build.number` optional), and only a condition that cannot be true without it: one using `not`, `or` or `!=` covers nothing, and neither does its `{% else %}` branch. A default covers only the name it filters: in `{{ a|default:b }}` the fallback `b` must exist.

**Changing what a step sequence reads from.** Saving the target variables refuses a change that would leave a `vars.<name>` the step sequence reads undeclared; a problem the step sequence already had does not stop an unrelated edit. Changing the dimension group, or reassigning the application to another one, is not refused because a step sequence reads a dimension it removes, just as it does not refuse over the target variable entries and deployment rules it strands: one dimension group serves many applications, and refusing would leave no order to rename a dimension in. The reassign preview lists each such read, and a deploy is refused until the step sequence is changed.

The check covers the application's step sequence only. A registry step type's own spec is rendered against its inputs, not these namespaces, and is not checked: a `{{ greeting }}` there is satisfied by the step's `greeting` input. In the application's step sequence, every string is rendered against the namespaces alone, so no flat name there can be satisfied by a step type's input.

### Upgrading from flat names

Before namespaces, dimension values, version metadata and the built-ins were top-level names: `{{ environment }}`, `{{ git_sha }}`, `{{ version }}`. The upgrade that introduced namespaces rewrote every application's step sequence once, best-effort:

| Was | Became |
|---|---|
| a dimension of the application's dimension group, `{{ environment }}` | `{{ target.environment }}` |
| `{{ version }}` | `{{ version.name }}` |
| `{{ previous_version }}`, `{{ deployed_by }}` | `{{ deploy.previous_version }}`, `{{ deploy.deployed_by }}` |
| `{{ artifacts.x.url }}` | `{{ version.artifacts.x.url }}` |
| `vars.*`, `secrets.*` | unchanged |
| any other name, `{{ git_sha }}` | `{{ version.metadata.git_sha }}` |

Names inside tags (`{% if previous_version %}`) and before or after filters were rewritten too; names a template binds itself (`{% for host in hosts %}`, `{% with %}`, `{% set %}`) were not. A value that did not parse as a template was left as it was. Deploys created before the upgrade kept the step sequence and variables they were created with. **Review your step sequence after upgrading**: a name that was never set, such as an input or a typo, became `version.metadata.<name>`.

### Naming rules that bite

A variable name must be letters, digits and underscores. This applies to **dimension names, version metadata keys and artifact names**, and breaking it fails in ways worth knowing:

- **A dimension name or top-level version metadata key with a dash or a dot is refused when it is saved.** Saving a dimension group with a dimension named `cloud-provider`, or creating or updating a version with metadata key `build.number`, fails with an error naming the key and this rule. Keys nested inside a metadata value are not checked. Name a dimension `cloud_provider`, never `cloud-provider`.
- **A name saved before this was enforced cannot be read.** `{{ target.cloud-provider }}` is read as arithmetic. Rename the dimension or create a new version.
- **An artifact named `my-app-binary` cannot be referenced.** `{{ version.artifacts.my-app-binary.url }}` is read as arithmetic, so it is refused as reading an artifact `my` and the names `app` and `binary`. Name artifacts `my_app_binary`.

### Other things to know

- **An undefined variable is refused**, not rendered empty. See [a variable nothing provides is refused](#a-variable-nothing-provides-is-refused).
- **Values are inserted as-is.** Nothing is escaped, for HTML or anything else: a value containing `"`, `&`, `<`, `'`, a backslash or a newline reaches the step exactly as written. Each string in a step's `spec` is rendered on its own, so a value cannot break the structure around it; it can only ever be text inside the string it was inserted into. If a step needs a value escaped for a shell, a URL or a JSON string, do that in the step (or with a filter such as `urlencode`). A registry step type's own spec is rendered the same way. Keys in a `spec` are not templates, only values are, and a tag cannot reach from one string into another: an `{% if %}` opened in one value must be closed in the same value. `{% autoescape %}` is refused, as there is no escaping to turn on or off; use the `escape` filter where a step does need HTML.
- **`{{.target.environment}}` is not valid.** That is Go template syntax; here it fails the step with `failed to parse template`, followed by where and why. Always write `{{ target.environment }}`, with spaces and no leading dot.

## Target variables

Some values a step needs depend on where it deploys: `target_server` is `prod-server` for production and `non-prod-server` everywhere else. An application declares such a value once, as a target variable, and a step reads it as:

```
{{ vars.target_server }}
```

A target variable holds entries, each naming the deploy targets it applies to by listing values for some dimensions, with one string value or the name of a secret. For a deploy target, the matching entry with the highest priority applies, and among those the one naming the most dimensions; an entry naming no dimensions is the default. The document that declares them, every rule for saving it, and where it is edited (the application's **Variables** tab) are in [target variables](target-variables.md).

### Entries that tie refuse the deploy

Two entries tie on a deploy target when both match it with the same priority and as many dimensions named. Saving a document with a tie between different values is refused, but a later change to the dimension group, or reassigning the application, can make a new combination valid where entries tie. A deploy to that target is refused before any step runs, whether or not a step reads the variable, rather than either value being picked silently. Saving the target variables again lists every tie to fix.

### A variable with no value refuses the deploy

A deploy whose step sequence reads a target variable the application does not declare, or one with no entry for the deploy target, is refused when it is created, before any step runs. The message names every such variable and the deploy target. This is the same as a secret reference that matches no secret, and as [any other template variable nothing provides](#a-variable-nothing-provides-is-refused).

Any `vars.<name>` (or `vars['<name>']`) inside a `{{ }}` expression anywhere in the step sequence counts as a read, including with a filter (`{{ vars.name|upper }}`). A read the template says is optional does not: one with a `default` filter, one inside a tag (`{% if vars.name %}`), and one inside an `{% if %}` branch that tests it. A value bound in a tag and used later (`{% with a=vars.name %}{{ a }}{% endwith %}`) is read in the tag, so it is optional too. Text outside a tag, and `{# #}` comments, do not either. A variable no step reads may have no value for some targets; that refuses nothing.

### Kept with the deploy

Values are resolved when a deploy is created and kept with it: editing the target variables afterwards does not change a deploy that already exists, and the deploy's API response lists the values it runs with under `target_variables`. They are rendered the same way for a step that runs in LaunchBay and one that runs on a satellite. A value is not a secret: it is neither masked nor resolved on the satellite, so do not put anything sensitive in one. For a value that must stay secret, give the variable [secret entries](target-variables.md#secret-entries) instead: a step reading it gets the chosen secret's placeholder, resolved and masked exactly as `{{ secrets.NAME }}` is, and the deploy pins that secret when it is created, or is refused when it cannot.

### Its own namespace

`vars` is its own namespace. `{{ version.metadata.target_server }}` is not a target variable, and a dimension or metadata key called `target_server` never changes `{{ vars.target_server }}`. That way a reader can tell where a value came from, and the sources can never collide.

## Secrets

Secrets are not variables. They are never part of the map above, never rendered by the template engine, and their values never reach LaunchBay's own logs or database in plaintext. A step sequence names a secret and LaunchBay arranges for the value to appear only inside the process running the step. See `adr/secrets/satellite-side-resolution.md` for why.

One spelling, exactly:

```
{{ secrets.DB_PASSWORD }}
```

Names are uppercase letters, digits and underscores, starting with a letter. A reference may sit inside a longer value, which is how a connection string is written:

```
postgres://app:{{ secrets.DB_PASSWORD }}@db.internal/app
```

Nothing else is a reference. These are **rejected when the step sequence is saved**, because the template engine would quietly render each as an empty string and the deploy would succeed with the secret missing:

```
{{ secrets["DB_PASSWORD"] }}     ✗ bracket form
{{ secrets.DB_PASSWORD|upper }}  ✗ filters
{% if secrets.FLAG %}            ✗ tags
{{ secrets.db_password }}        ✗ lowercase
```

### Where a reference may appear

A reference belongs in a step's `spec`. It is refused in two places:

- **A step's `if` condition.** Conditions are evaluated by LaunchBay, which never holds a secret value.
- **An input's `default`.** Defaults are stored on the application, which is no place for a credential.

### Which secret a name resolves to

When a deploy is created, each name is matched against the secrets visible to the application, narrowest scope first: the application's own, then its application group's, then the organization's. The first scope holding a secret of that name wins, so an application's secret shadows a group's or the organization's of the same name. Within one scope a name is unique. A secret is the same on every deploy target; to use a different secret per target, give a [target variable](target-variables.md) secret entries and read it as `{{ vars.NAME }}`.

**A name that matches no secret rejects the deploy**, naming the reference. The step sequence is not rewritten and no step runs.

### Effective secrets and where a secret is used

The application's Secrets page links to **Effective Secrets**: every secret name the application can use, the scope it resolves from, the secrets of the same name at wider scopes it shadows, and where the application uses it (its target variables' secret entries naming it, and its step sequence's direct `{{ secrets.NAME }}` references). It is the same on every deploy target, and shows names and sources, never values. The API is `GET .../applications/{application_id}/effective-secrets`.

A secret's own page shows **where it is used**: each application it resolves for, split into target variable entries naming it and direct references in the step sequence. For an organization or application group secret that spans every application that can see it, except those where a narrower secret of the same name shadows it, since those use the narrower one. The API is `GET .../secrets/{secret_id}/references` at each scope.

**Deleting a secret that is used is allowed.** The confirmation lists where it is used and warns; it does not refuse, because a narrower secret is sometimes deleted on purpose so a wider one takes over. A deploy that then needs a name no visible scope holds is refused when it is created, as above.

### Secret inputs on a step type

A step type may declare an input as holding a credential:

```json
{ "name": "password", "type": "string", "kind": "secret" }
```

Such an input must reference a secret, directly or through a [secret-valued target variable](#secret-valued-target-variables); a literal value is refused when the step sequence is saved. That is the one place the shape of a step sequence can stop a credential being pasted in. A secret input cannot have a default value.

### Where the value is read

Most steps run on a satellite, which reads the value itself: from LaunchBay for a centralized backend, or directly from a Kubernetes Secret or Vault for a backend only the satellite can reach. The stdlib step types (`stdlib.log`, `stdlib.wait`, `stdlib.githubactions`) run inside LaunchBay instead, so **a stdlib step may only reference secrets in a centralized backend**. Referencing a decentralized one is refused when the step sequence is saved.

### Secret-valued target variables

A [target variable whose entries name secrets](target-variables.md#secret-entries) is a secret reference to these rules: `{{ vars.db_creds }}` is held to them as `{{ secrets.NAME }}` is. A target variable whose entries hold values is a plain value, like any other text.

- **In a `kind: secret` input** a secret-valued target variable is accepted. A literal-valued one, or one the application does not declare, is refused as a literal is.
- **In a step's `if` or an input's `default`** a secret-valued target variable is refused.
- **In a step LaunchBay runs itself** (the stdlib types) a secret-valued target variable is refused unless every secret its entries name, at every scope the application can see it, is in a centralized backend. Which entry applies depends on the deploy target, unknown when saving, so every entry counts. The message names the entry whose secret is in a decentralized backend, and the step, e.g. `target variable db_creds, entry 2: names DB_CREDS_2, which comes from a backend only a satellite can read, but step "log" (spec.deploy.hooks.execute.steps[0]) is of step type "stdlib.log", which runs in Launchbay itself`.
- **Anywhere else in a step's `spec`** it is allowed, including composed into a longer string.

The rules are checked from both sides. Saving the step sequence checks it against the saved target variables, and saving the target variables checks the saved step sequence against them: a change that would make it break one of these rules (a variable a secret input reads turning literal or being removed, or a variable a condition reads starting to name secrets) is refused, naming the step. A problem the step sequence already had, such as one saved before these rules existed, does not stop an edit to the target variables, even one that renumbers its entries.

Whichever process resolves a value masks it in everything it writes to the deploy log: each occurrence becomes `***`. Masking is by exact match, so a value a container transforms before printing (base64, for example) is not caught. That limitation is shared with every CI system.

## Artifacts

Artifacts uploaded for a version become downloadable inside a step, but only when the step sequence names them:

```json
"artifacts": [{ "name": "api_gateway_jar" }]
```

Each named artifact that exists on the version being deployed, and is ready, gets a pre-signed URL at `{{ version.artifacts.api_gateway_jar.url }}`, when artifact storage is configured. A step reading the URL of an artifact the step sequence does not name is refused when the step sequence is saved; one reading the URL of a named artifact the version has no URL for is refused when the deploy is created, saying why. A named artifact no step reads refuses nothing. Remember the naming rule above: underscores, not dashes.

## What does not work yet

Two things are accepted by the editor and the schema, and then do nothing at all. Both are written up as tickets.

### Inputs are not implemented yet

`spec.deploy.inputs` is parsed and validated, and has **no effect on a deploy**:

```json
"inputs": [
  { "name": "what", "type": "string", "required": true, "prompt": true }
]
```

- There is no way to supply a value. The deploy API takes a version and targets, nothing else, and the deploy dialog has no fields for inputs.
- `required` is not enforced. A deploy with no value for a required input runs anyway.
- `default` is never applied.
- `prompt` does nothing. Nothing anywhere reads it.
- The name is not a variable. `inputs` is reserved for them, and `{{ inputs.what }}` is refused when the step sequence is saved.

Until that changes, pass per-deploy values as **target dimensions**, or attach them to the version as **metadata**. Both are real variables.

### `if` conditions are not evaluated

A step's `if` is parsed, offered by the editor, and never looked at. **Every step runs**, whatever its condition says. Use a step type that exits early if you need a step to be conditional.

## When things are checked

| | |
|---|---|
| **When you save** | The document is validated against the schema, the secret rules run (spellings, secrets in `if` or in a default, literals in secret inputs, and stdlib steps referencing decentralized secrets, with secret-valued target variables counted as secrets), and every template variable it reads must be one a deploy could provide. Saving target variables re-runs the rules against the saved step sequence. |
| **When a deploy is created** | The document is validated again, variables are assembled, target variables are resolved for the deploy target, and every secret reference, and the secret each secret-valued target variable's entry names, is pinned to a concrete secret. A reference or secret entry that matches nothing, a target variable a step reads with no value, target variable entries that tie with different values, or any other template variable the deploy does not provide (version metadata, an artifact URL) reject the deploy here. |
| **When a step runs** | Its `spec` is rendered with the variables. A template that does not parse fails the step here. |

## Troubleshooting

| What you see | What it usually means |
|---|---|
| A deploy ran and did nothing | A misspelt key: `hoooks`, or steps under a hook that does not exist. |
| A deploy is refused after upgrading, naming `version.metadata.<name>` | The upgrade moved a name it did not recognise to `version.metadata.<name>`, and the version has no such key. See [upgrading from flat names](#upgrading-from-flat-names). |
| `failed to parse template` | Go-style `{{.target.name}}` syntax, or an unclosed `{{`. |
| The save or the deploy is refused, naming a `{{ variable }}` | Nothing provides it: a typo, a flat name without its namespace (`{{ environment }}` rather than `{{ target.environment }}`), an input, metadata the version was not created with, or an artifact the version has no URL for. The message says where a value of that namespace comes from. If the value is optional, say so with `\|default:""`. |
| A value is empty in the log | The variable exists and is empty, or a `default` or `{% if %}` made it optional. |
| A value renders as `0` | A variable name with a dash in it, saved before names were checked. |
| `***` in the log | A resolved secret, masked. Working as intended. |
| The deploy is refused, naming a secret | No secret with that name is visible to the application. Check [Effective Secrets](#effective-secrets-and-where-a-secret-is-used) on the Secrets page. |
| The deploy is refused, naming a target variable | The step sequence reads `vars.<name>`, and either the application declares no target variable by that name (a typo?) or none of its entries matches the deploy target. Add an entry for that target, or a default entry naming no dimensions. |
| The deploy is refused, naming a target variable and entries that tie | Two entries match the deploy target with the same priority and as many dimensions named, and their values differ. Usually a dimension group change made that target valid after the target variables were saved. Raise one entry's priority, or make one name more dimensions. |
