---
status: accepted
date: 2026-09-28
---

# One variable model: secrets say who, target variables say which target

A step could read values from six sources that used four naming styles and
three different rules for deciding which deploy target gets which value.
Worst, a secret's dimension binding and a target variable both answered
"which value for this target?", with two selector languages (globs versus
exact values) and two precedence models (no overlap versus priority, then
specificity). We decided that **a secret says who may use a value, and a
target variable says which deploy target gets which value**, and that
**every template variable lives under a namespace and refuses when undefined**.

## Secrets and target variables

A secret is a name, a scope, a backend and a path. It has no dimension
binding. Scope still controls visibility and shadowing, so a secret defined
once at organization or application group level is reused by every
application below it.

A target variable is the only thing whose value depends on the deploy
target. Each entry holds either a literal (`value:`) or the name of a secret
(`secret:`), and all entries of one target variable are the same kind, so
whether a reference is secret never depends on the target. The chosen
entry's secret is found by the same scope walk a `{{ secrets.NAME }}`
reference uses and pinned when the deploy is created; the target variable's
recorded value is that reference's placeholder token. Rendering inserts the
token like any other value, and resolution and masking happen exactly as in
[satellite-side resolution](../secrets/satellite-side-resolution.md): no second
resolution path exists. `{{ secrets.NAME }}` directly in a step stays, for
secrets that are the same on every target.

## Namespaces and undefined references

Every template variable a step's spec can read sits under one reserved root
that says where it came from: `target` (dimension values), `version` (its
name, metadata and artifacts), `deploy` (who started it and the version it
replaces), `vars`, `secrets`, and `inputs` (reserved). Nothing user-defined is
top-level, so no dimension, metadata key or artifact name has to be reserved,
and none can shadow another. A registry step type's own spec keeps its
separate, flat context of its inputs.

A reference to a template variable that does not exist is refused: at save
time when it is knowable then (namespace, dimension, target variable,
secret), and at deploy creation when it depends on the version (metadata,
artifacts). `{{ x|default:"y" }}` and names inside tags are the escape
hatches, and so is a name read inside an `{% if %}` branch whose condition
tests it and cannot be true without it, which is only rendered where it is
present. Deploy creation checks
everything the save does too, against the context the steps will render
with, since a step sequence may have been saved before the check existed or
broken since. Only the application's step sequence is checked: a registry
step type's own spec renders in its own context of renderable inputs, and in
the application's step sequence no flat name can be one.

What a version "has" is what the steps will render with: an artifact has a
URL only when `spec.deploy.artifacts` lists it (knowable, so refused at save
otherwise), the version has it ready, and artifact storage is configured.
Reading one without a URL refuses the deploy with the reason, where it used
to render empty.

Saving target variables refuses a change that would leave a `vars.NAME` the
step sequence reads undeclared, as it does for the secret rules, and only
for problems the change introduces. Editing a dimension group or reassigning
an application to another is not refused over a `target.<dimension>` it
removes: one group serves many applications, a rename would have no order
that works (the step sequence cannot be saved reading a dimension its group
does not yet declare), and those edits already strand target variable
entries and deployment rules without refusing. The reassign preview lists
the reads it would strand, and deploy creation refuses until they are fixed.

This is a hard cut. One upgrade rewrites stored step sequences on a
best-effort basis and refuses to run while any secret still has a binding
narrower than "all values"; there is no compatibility period and no setting.

## Considered options

- **Keep scoped secrets and improve them.** Rejected: two selector languages
  and two precedence models forever, or priority ported into bindings and
  both maintained. Authors would still have to learn which mechanism to use
  for a value that varies by target.
- **One mixed table of secrets and variables with optional scoping**, as
  Octopus does. Rejected: no clean split between secret and plain values, and
  a secret is global unless someone remembers to scope it. Keeping secrets a
  separate model also leaves room for rotation, change triggers and "where is
  this secret used".
- **A `{{ secrets.X }}` template inside a variable's value** instead of a
  typed `secret:` field. Rejected: it brings back ordering between variables,
  which [target variables](target-variables.md) avoided, and "where is this
  secret used" would mean parsing templates instead of reading a field.
- **A variable that mixes secret and literal entries.** Rejected: a
  `kind: secret` input could then be satisfied on one target and not another,
  and the save-time rules would depend on the target.
- **A compatibility release, or a setting for strict undefined.** Rejected:
  the rewrite migration removes most of the breakage a flag would stage, and
  a setting makes whether a deploy succeeds depend on configuration invisible
  from the step sequence.
