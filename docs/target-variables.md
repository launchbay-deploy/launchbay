# Target variables

A target variable is a named value an application's steps can read, whose value depends on the deploy target: `target_server` is `prod-server` for production and `non-prod-server` everywhere else. A step reads it as `{{ vars.target_server }}`. How steps read them, and when a deploy is refused over one, is in [step sequences](step-sequences.md#target-variables). This page is the reference for the document that declares them, and for where it is edited and shown.

A target variable can also choose a **secret** per deploy target: its entries then name secrets instead of holding values, and a step reading it gets the chosen secret with the same safety as `{{ secrets.NAME }}`. See [Secret entries](#secret-entries).

The term is defined in `backend/CONTEXT.md`, and why it works this way is in `adr/target-variables/target-variables.md` and `adr/target-variables/one-variable-model.md`.

## The document

An application's target variables are one document, saved and replaced as a whole. The Variables tab's editor opens it as JSON, like every other editor in the app, and its toggle shows the same document as YAML. In YAML:

```yaml
variables:
  - name: target_server
    entries:
      - value: non-prod-server            # no dimensions: the default
      - dimensions:
          environment: [prod]
        value: prod-server
  - name: region_suffix
    entries:
      - dimensions:
          region: [eu]
        value: "-eu"
      - dimensions:
          environment: [prod]
          region: [eu]
        value: "-eu-prod"
        priority: 60
```

As JSON, which is also what the API takes and returns:

```json
{"variables": [
  {"name": "target_server", "entries": [
    {"value": "non-prod-server"},
    {"dimensions": {"environment": ["prod"]}, "value": "prod-server"}
  ]}
]}
```

### Fields

| Field | Type | Required | Default | |
|---|---|---|---|---|
| `variables` | list of variables | Yes | | Every target variable the application has. A variable left out is removed; `variables: []` removes them all. |
| `variables[].name` | string | Yes | | What a step reads, as `{{ vars.<name> }}`. Letters, digits and underscores only, unique within the application. |
| `variables[].entries` | list of entries | No | `[]` | The variable's values and the deploy targets each applies to. A variable with no entries has no value anywhere. |
| `entries[].dimensions` | map of dimension name to list of values | No | `{}` | The deploy targets this entry applies to: for each dimension it names, the values it applies to. A dimension it does not name matches any value, so an entry naming no dimensions applies to every deploy target and is the default. |
| `entries[].value` | string | One of `value` and `secret` | | The value, taken literally: it is not a template. An empty string is a value. |
| `entries[].secret` | string | One of `value` and `secret` | | The name of a secret, making this a [secret entry](#secret-entries). A variable's entries all have `value` or all have `secret`. |
| `entries[].priority` | integer 0–99 | No | `50` | Higher wins. See below. |

What is saved is what is read back, with every `priority` filled in and `dimensions` present on every entry. An entry has exactly one of `value` and `secret`.

### Which entry applies

For a deploy target, of the entries that match it:

1. the one with the highest `priority` applies,
2. and among those, the one naming the most dimensions.

So a default entry (no dimensions) loses to any entry that names a dimension at the same priority, and raising an entry's priority lets it override a more specific one. A variable whose entries all fail to match has **no value** for that target, which is different from an empty string.

Two entries **tie** on a target when both match it with the same priority and as many dimensions named. With equal values that is harmless (two secret entries naming the same secret are equal values); with different values neither is picked, and the document is refused (below).

### Secret entries

An entry can name a secret instead of holding a value:

```yaml
variables:
  - name: db_creds
    entries:
      - secret: DB_CREDS_1             # default: dev, staging, anything not named below
      - secret: DB_CREDS_2
        dimensions: { environment: [prod] }
```

A variable made of secret entries is **secret-valued**, and a step reads it as any other, `{{ vars.db_creds }}`. Which entry applies is decided exactly as for values. The secret the entry names is then found the way a `{{ secrets.NAME }}` reference is, by the scope walk from the application (application, then application group, then organization), so a secret defined once at the organization serves every application's target variables. A secret's scope says who may use it; the target variable says which deploy target gets which one.

- **Everything a secret reference gets.** When a deploy is created, the chosen secret is pinned, and the variable's value on the deploy is that secret's placeholder, never the value. Rendering puts the placeholder in the step; the satellite (or LaunchBay itself, for a step it runs with a centralized backend) replaces it with the value and masks the value in everything the step prints. The value never passes through LaunchBay otherwise.
- **All one kind.** A variable's entries all hold values or all name secrets, so whether a variable is secret never depends on the deploy target.
- **Pinned or refused.** A deploy whose chosen entry names a secret that cannot be pinned for the application (no visible scope holds it any more, because it was deleted after the variable was saved) is refused when it is created, naming the target variable, the secret and the deploy target. This happens whether or not a step reads the variable.
- **Listed where the secret is used.** A secret's *where used* (on its page, in its delete confirmation, and in the application's Effective Secrets) lists the target variable entries naming it, next to direct `{{ secrets.NAME }}` references. See [effective secrets and where a secret is used](step-sequences.md#effective-secrets-and-where-a-secret-is-used).
- **Shown by name.** The deploy shows a secret-valued variable as the secret it was pinned to, with its scope and backend, and lists that secret among the deploy's secrets, marked with the variable.
- **Held to the secret rules.** Where a step sequence may read a secret-valued variable is decided as for `{{ secrets.NAME }}`: not in a condition or an input default, satisfies a `kind: secret` input, and in a step LaunchBay runs itself only when every secret its entries name is in a centralized backend. See [secret-valued target variables](step-sequences.md#secret-valued-target-variables).

### What saving refuses

Saving is refused as a whole, with every problem listed, when:

- a name is not letters, digits and underscores, or is used by two variables;
- a `priority` is outside 0–99;
- an entry names a dimension the application's dimension group does not declare, or a value that dimension does not have;
- an entry lists a dimension with no values (`environment: []`), which could never match;
- an entry has both `value` and `secret`, or neither;
- a variable's entries mix values and secrets;
- a secret entry names a secret that no scope the application can see holds (the application's own, its application group's, or the organization's);
- the change would make the application's saved step sequence break one of the [secret rules](step-sequences.md#secret-valued-target-variables) it does not break today: a variable a `kind: secret` input reads turning literal or being removed, or a variable a condition, an input default or a step LaunchBay runs itself reads naming secrets it may not; or a variable the step sequence reads [without saying it is optional](step-sequences.md#a-variable-nothing-provides-is-refused) being removed. The message starts `the step sequence would break:` and names the step;
- two entries tie with different values on any valid combination of the dimension group. The message names the variable, the entries by their position (counted from 1) and the combinations, the first three and then a count. A tie only on a combination the group's rules forbid is not refused: nothing can deploy there.

Each message names the variable and, where there is one, the entry, e.g. `target variable "target_server", entry 2: dimension "enviroment" is not declared by the application's dimension group`.

### After the dimension group changes

Editing the dimension group, or reassigning the application to another one, does not touch target variables. That can leave things the save rules would refuse:

- **An entry naming a dimension or value the group no longer declares** is kept and matches nothing. The Variables tab flags it, and reassigning previews it (a secret entry by the secret it names; the reassign preview's `target_variables` carry `secret` for one). Remove it or rename what it names; saving the document is refused until then.
- **A tie on a newly valid combination** refuses deploys to that target, whether or not a step reads the variable. Saving the document again lists every tie to fix.

## Where it is edited and shown

### The Variables tab

Each application has a **Variables** tab with the document in the same editor step sequences use: JSON when it opens, YAML on the toggle. The editor knows the document's schema, including the dimension group's dimensions and values, so it flags anything else as you type and completes them: in JSON a suggestion pops up as you type a quote, in YAML as you start a key or press Ctrl+Space. JSON typed while the toggle shows YAML is accepted, since YAML reads JSON, but gets YAML's completion rather than JSON's.

- **Save** replaces the document; afterwards the editor shows what was saved, defaults filled in. A refused save lists every problem inline. **Discard** throws away unsaved changes.
- An empty editor is not saved. To remove every variable, write `variables: []`.
- Leaving the tab or closing the page with unsaved changes asks first. The browser's back button does not.
- Entries stranded by a dimension group change are listed next to the editor, with what each names that the group no longer declares.

### Values per deploy target

Next to the editor, a table shows what every valid combination of the dimension group would get from the document **as it is typed**, before it is saved: one row per combination, one column per variable. Hovering a cell shows which entry supplied the value. A secret-valued variable's cell shows the secret a deploy there would pin and the scope it is found at for this application, as `→ DB_CREDS_2 (organization)`, never a value; hovering adds its backend. A secret entry whose secret no scope the application can see gives there is marked **cannot be pinned**: a deploy there is refused. A cell with no value, and a cell where entries tie, are marked too. Problems are listed above the table; when the document would not be saved for a reason other than ties, secrets no scope holds, or the step sequence breaking, they are shown instead of the table.

The table comes from the backend's preview, the same resolution a deploy makes, so the two cannot disagree:

```
POST /api/v1/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/target-variables/preview
```

It takes the same body as saving, changes nothing, and returns:

| Field | |
|---|---|
| `problems` | What would stop the document from being saved, the same messages saving gives. Empty when it would save. |
| `dimensions` | The dimension group's dimensions, in name order. |
| `variables` | The variables' names, in document order. |
| `rows` | One per valid combination: its `dimensions` values in the order above, and one `cells` entry per variable. A cell has the 1-based `entry` that applies and what it gives, in the deploy's shape: `value` for a literal, or for a secret-valued variable `secret` (`{"name": "DB_CREDS_2", "scope": "organization", "backend": "database"}`, found by the scope walk a deploy pins with, never the value or placeholder) or, when no visible scope holds a secret of that name, `unpinnable_secret` with the name. A cell with no value has nothing; one where entries tie has `tied_entries`. Empty when the document has problems other than ties, secrets no scope holds, and the step sequence breaking. |
| `read_by_steps` | One per variable: whether the application's saved step sequence reads it without saying it is optional (a `default` filter, a tag, or an `{% if %}` that tests it). |
| `undeclared_reads` | Names the saved step sequence reads that the document does not declare. |

### Starting a deploy

Once a deploy target is chosen, the new-deploy dialog lists each target variable's value for it, from the saved document; a secret-valued variable as the secret it would get and where that is found, `db_creds → DB_CREDS_2 (organization)`. It says **the deploy will be refused** when a step reads a variable with no value for that target, when a step reads a name the document does not declare, when entries tie there, or when a secret-valued variable's secret cannot be pinned. A variable with no value that no step reads is only shown muted. The deploy itself still decides.

### After a deploy

A deploy keeps the values it was created with; editing the document later does not change it. The deploy detail page lists them under **Target variables** (an empty string is shown as *(empty string)*, and a secret-valued variable as `db_creds → DB_CREDS_2 (organization, database)`), the deploy's API response has them as `target_variables`, and so does the MCP server's `get_deploy`. There each variable is `{"value": "..."}`, or for a secret-valued one `{"secret": {"name": "DB_CREDS_2", "scope": "organization", "backend": "database"}}`: the placeholder is never shown. A secret pinned for a variable is also among the deploy's `secret_references`, with `target_variable` naming the variable.

## API

| | |
|---|---|
| `GET .../applications/{application_id}/target-variables` | The document, with an `ETag` header. `{"variables": []}` when there are none. |
| `PUT .../applications/{application_id}/target-variables` | Replace the document. Requires `If-Match` with the ETag last read: without it the save is refused with `428`, and when the document has changed since, with `412`; read it again and reapply the change. `?dry_run=true` runs every check and keeps nothing. Refusals of the document itself are `422`, listing every problem. |
| `POST .../applications/{application_id}/target-variables/preview` | Resolve a document without saving it, as above. Takes no `If-Match`. |

Every path starts with `/api/v1/organizations/{org_id}/application-groups/{app_group_id}`. The document's ETag is its own: saving it does not change the application's, and changing the application's settings or its step sequence does not change it.

Over MCP, `get_target_variables` reads the document with its `etag`, `preview_target_variables` previews one, and `save_target_variables` replaces it, taking `etag` and `dry_run` as `PUT` takes `If-Match` and `?dry_run=true`, and needing the `configure` scope. A secret entry names a secret exactly as here; secrets themselves cannot be created or set over MCP, and their values never appear. See [MCP](mcp.md).

To change one variable, read the document, change that variable, and send the whole document back: a variable left out is removed, and `"variables": null` counts as `[]`, removing them all.
