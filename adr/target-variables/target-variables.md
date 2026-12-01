---
status: proposed
---

# Target variables

Some values a step needs depend on where it deploys: `target_server` is `prod-server` for production and `non-prod-server` everywhere else. Target variables let an application declare such values once, as entries that each name the deploy targets they apply to (by listing values for some dimensions, the same shape as a deployment requirement rule's match) and hold a literal string. They belong to one application; shared sets across applications are out of scope. The document's reference, and where it is edited, is `docs/target-variables.md`.

Steps read them namespaced, as `{{ vars.target_server }}`, unlike the flat variables that dimension values and version metadata become, so they can never collide with either and a reader can tell where a value came from. For a deploy target, the entry with the highest priority (0-99, higher wins, default 50) applies, and among those the one naming the most dimensions; an entry naming no dimensions is therefore the default. Two entries that would still tie on a valid combination with different values are refused when saved, and a deploy to a target where a later change to the dimension group created such a tie is refused, rather than either value being picked silently. Values are decided when a deploy is created and kept with it. A deploy whose step sequence references a target variable that does not exist, or has no value for the deploy target, is refused when it is created, naming the variable and the target, the same way an unmatched secret reference is. This deliberately differs from flat variables, which render empty when undefined. An entry naming a dimension or value the group does not declare is refused when saved; one stranded later by editing the group or reassigning the application is left alone and matches nothing.


Smaller rules that follow: names are held to the variable-name rule (letters, digits and underscores) and are unique within the application; an empty string is a value, and "no value" means no entry matched; a tie between entries with equal values is not a conflict; the reassign preview lists entries a new dimension group would strand; and entries are edited as YAML against a schema, next to a live table of every valid combination's values, with no click-first form for now. Who may edit them follows the rest of an application's settings, and no edit history is kept: each deploy records the values it ran with.

## Considered options

- **Flat names** (`{{ target_server }}`), like version metadata. Rejected: it adds a third source to a namespace where dimension values already silently overwrite metadata.
- **Specificity before priority.** Rejected: priority would then only break ties, which is not what "override" means to the person setting it.
- **Templated values** (`{{ environment }}-server`, or a `{{ secrets.X }}` inside a value). Rejected for now: it brings back ordering between variables. The reason once given alongside it, that a sensitive value that differs by target is a secret with a dimension binding, is superseded by [one variable model](one-variable-model.md): such a value is now a target variable whose entries name secrets.

## Follow-ups

Both follow-ups are settled by [one variable model](one-variable-model.md): target variable entries may name a secret and secrets lose their dimension binding, and every template variable moves under a namespace and refuses when undefined, as a hard cut rather than with a compatibility period.

- **Overlap with secrets and templating.** A target variable and a secret's dimension binding both answer "which value for this target". Revisit whether values may be templated or reference secrets once target variables are in use.
- **Namespacing the existing variables.** Dimension values and version metadata are still flat, top-level variables. Moving them under namespaces (`target`, `version`) is a breaking change to every step sequence and needs its own project with a compatibility period. `vars` is deliberately neither of those words. That project should also decide whether an undefined flat variable fails the way a missing target variable does, rather than rendering empty.
