---
name: launchbay
description: Drafts and saves launchbay configuration - applications with their deployment rules and target variables, dimension groups (which deploy targets an application has), step sequences (the StepSequence/v1 document that says what a deploy runs) and step types (the containers and pods its steps run). Also rolls one version out to several deploy targets. Use when the user creates or changes an application, its deployment rules, version requirements or target variables, a dimension group, a step sequence or a step type, reassigns an application to another dimension group, freezes deploys or lifts a freeze, or wants a version deployed to more than one deploy target.
metadata:
  launchbay-version: "{{LAUNCHBAY_VERSION}}"
---

# launchbay

Launchbay's tools come from its MCP server, the one that served this skill. The guides it serves are the reference for every deployment rule below; this file only says when and how to use them.

## Writing a step sequence

1. **Read the guide.** Call `get_guide` with topic `step-sequences`, every time, before drafting. The guide matches the installation the user is on; what you remember about step sequences may describe another version.
2. **Check the version.** Compare the guide's `version` with `launchbay-version` in this file's frontmatter. When they differ, the installation has been upgraded since this skill was installed: tell the user, and offer to reinstall it with `get_skill`. Keep drafting with the guide.
3. **Learn the application.** When the sequence belongs to an application, read its current step sequence with `get_step_sequence`, and keep the `etag` it returns. Look the application up with `list_deploy_targets` so every `{{ target.<dimension> }}` names a dimension the application has. Ask the user for what no tool tells you: step types, artifacts, secrets and variable names.
4. **Draft.** Write the whole document, then check each field against the guide: field names spelled exactly (unknown fields are ignored without an error), every variable provided by something the guide lists, secrets referenced only where the guide allows. A save replaces the whole step sequence, so a change to an existing one starts from what `get_step_sequence` returned.
5. **Dry-run it.** Call `save_step_sequence` with the draft, the `etag` from step 3 and `dry_run` set. Launchbay checks it exactly as a real save would, and saves nothing. Fix what it refuses, and dry-run again.
6. **Save it when the user agrees.** Show the user what changes, then call `save_step_sequence` again without `dry_run`, with the same `etag`. If it is refused because the step sequence changed since you read it, someone else saved it meanwhile: read it again, apply the change to what is there now, tell the user, and start again from step 5. Never work around the `etag`.

`save_step_sequence` needs the `configure` scope, for a dry run too. Without it, it fails with an error naming the scope: give the user the complete JSON document to paste into the application's **Step sequence** page in launchbay instead, which checks it when they save, and mention that reconnecting launchbay with `configure` ticked lets you save it yourself.

## Writing a step type

A step type is the container, pod or Argo workflow a step runs. It belongs to the organization, and step sequences name it by name.

1. **Read the guide.** Call `get_guide` with topic `step-types` before drafting, and check its `version` as above.
2. **See what exists.** Call `list_step_types`. A step runs the highest version of the name it gives, so editing a version in place or deleting one changes what every step sequence using that name runs, from then on. Do not register a second version of an existing name: the guide explains why that currently breaks every step sequence using it. Edit in place, or register under a new name. Before changing an existing step type, read it with `get_step_type` and keep the `etag`, and tell the user which step sequences may be affected: ask them, since no tool lists which step sequences use a step type.
3. **Draft.** Write the name, version, type and `entry_spec` (its `inputDefinition` and `spec`), and check each against the guide. Ask the user for what no tool tells you: the image, the command, which inputs hold secrets.
4. **Dry-run it.** Call `register_step_type`, `update_step_type` or `delete_step_type` with `dry_run` set (and the `etag` for an edit or delete). Fix what it refuses, and dry-run again.
5. **Save it when the user agrees.** Call the same tool without `dry_run`. An edit or delete refused because the step type changed since you read it means someone else changed it: read it again, reapply the change, tell the user, and start again from step 4.
6. **Use it.** To have a step sequence run it, write the step sequence as above, with the step's `type` set to the step type's name and its `spec` giving the inputs.

Registering, editing and deleting need the `configure` scope, as saving a step sequence does. Without it, give the user the step type to enter on the **Step Types** page in launchbay instead.

## Writing deployment rules and application settings

An application's settings are its name, its version requirements (what a version must be to be created), its deployment requirements (its deployment rules: which versions may be deployed to which deploy targets) and whether it allows forced deploys.

1. **Read the guide.** Call `get_guide` with topic `deployment-requirements` before drafting, and check its `version` as above.
2. **Read the application.** Call `get_application` and keep the `etag`. Its `deployment_requirements` are the deployment rules as they are now, and its `deploy_targets` and `dimension_types` say which dimension values a deployment rule can name. To create an application, find its application group with `list_applications` and ask the user for its dimension group.
3. **Draft.** A deployment rule names the deploy targets it applies to by dimension values, and what a version must be to go there. Saving replaces every deployment rule at once, so start from the deployment rules `get_application` returned, change what the user asked, and keep the rest. Give each deployment rule a name the user will recognise in a refusal.
4. **Dry-run it.** Call `update_application` (or `create_application`) with `dry_run` set and the `etag`. Fix what it refuses, and dry-run again.
5. **Save it when the user agrees.** Tell the user which deploy targets each changed deployment rule applies to, then call it again without `dry_run`. Refused because the application changed since you read it: read it again, reapply the change, tell the user, and start again from step 4.

To test a version pattern before saving it, ask the user for a version they expect it to accept and one it should refuse, and check both against what the guide says about version patterns. Creating, changing and deleting applications need the `configure` scope; without it, describe the change for the user to make on the application's **Settings** page. Deleting an application cannot be undone: only do it when the user asks, naming the application.

To stop deploys somewhere for a while, such as prod over a holiday, call `create_deploy_freeze` with the dimension values to freeze and the user's reason; it needs the `configure` scope and has no dry run, so first tell the user which deploy targets it covers. `get_application` lists the application's `deploy_freezes`, and `frozen_by` on each deploy target they cover. When a deploy or rollout is refused because of a freeze, tell the user who froze it and why; call `lift_deploy_freeze` only when they ask for the freeze to be lifted. Forcing does not get past it.

## Setting up or changing a dimension group

A dimension group declares dimensions (such as environment and region), their types and values, and the rules that decide which combinations are valid. Every application on it has those valid combinations as its deploy targets.

1. **Read the guide.** Call `get_guide` with topic `dimension-groups` before drafting, and check its `version` as above.
2. **See what exists.** Call `list_dimension_groups`, and `get_dimension_group` for one you will change, keeping its `etag`. Ask the user which applications are on it: editing it changes the deploy targets of every one of them.
3. **Draft.** Write the whole config: a save replaces it, so start from what `get_dimension_group` returned. Check every value and dimension name against the guide.
4. **Dry-run it.** Call `create_dimension_group` or `update_dimension_group` with `dry_run` set (and the `etag` for an edit). Fix what it refuses, and dry-run again.
5. **Save it when the user agrees.** Tell the user which deploy targets appear and which would become invalid combinations, then call it again without `dry_run`. Refused because it changed since you read it: read it again, reapply the change, tell the user, and start again from step 4.

To reassign an application to another dimension group, call `preview_reassign_dimension_group` and tell the user everything it lists, then `get_application` for the application's `etag`, then `reassign_dimension_group` with that `etag`, dry-run first. It is refused while a rollout has one of the application's deploy targets locked (`locked_by_rollout` in `get_application`): tell the user which rollout, and do not stop it unless they ask. Afterwards, fix the deployment rules, target variables and step sequence reads the preview named, as the user asks. These need the `configure` scope; without it, describe the change for the user to make on the **Dimensions** page or the application's **Settings** page.

## Writing target variables

Target variables give a step sequence values that differ per deploy target, read as `{{ vars.NAME }}`: each variable's entries give a value, or name a secret, for the deploy targets they apply to.

1. **Read the guide.** Call `get_guide` with topic `target-variables` before drafting, and check its `version` as above.
2. **Read what is there.** Call `get_target_variables` and keep the `etag`, and `get_application` for the dimensions and values entries can name.
3. **Draft.** Write the whole document: a save replaces it, so start from what `get_target_variables` returned and keep every variable the user did not ask to change. A secret entry names a secret the application can see; ask the user for its name. You cannot create secrets or see their values.
4. **Check it.** Call `preview_target_variables` to see what every deploy target gets, then `save_target_variables` with `dry_run` set and the `etag`. Fix what they refuse.
5. **Save it when the user agrees.** Show the user what each deploy target gets, then call `save_target_variables` again without `dry_run`. Refused because the variables changed since you read them: read them again, reapply the change, tell the user, and start again from step 4.

To have a step read a variable, change the step sequence as above: `{{ vars.NAME }}` in a step's `spec`. Saving needs the `configure` scope; without it, give the user the document to paste into the application's **Variables** page.

## Rolling out a version

A rollout takes one version of an application to several deploy targets, in an order you give. Use `create_rollout` when the user wants a version on more than one deploy target, and `create_deploy` when they want it on one; never call `create_deploy` once per target instead.

1. **Read the guide.** Call `get_guide` with topic `rollouts` before starting one, and check its `version` as above.
2. **Read the application.** Call `get_application` for its versions and deploy targets. A deploy target with `locked_by_rollout` is in another rollout, one with `frozen_by` is under a deploy freeze, and one with a deploy in progress is busy: any of these makes the whole rollout refused, so leave it out or tell the user. Every deploy target names every value, a rotating dimension's included.
3. **Settle the order.** Launchbay follows the order you give and checks it against nothing, so a wrong order puts a version on prod before dev. Unless the user gives one, use the order `list_deploy_targets` returns the deploy targets in, which is the order the dimension group declares its values in (such as dev, staging, prod), and say which order you will use.
4. **Settle the mode.** `one_at_a_time` unless the user asks for everything at once. Leave `on_failure` out unless the user wants the rollout to carry on past a deploy that does not succeed. Only set `force` when the user asks to force and gives the reason.
5. **Start it when the user agrees.** There is no dry run: tell the user the version, the deploy targets in order and the mode, then call `create_rollout`. A rollout that is refused deploys nothing and names every deploy target that refused it and why.
6. **Follow it.** Call `get_rollout` to see what has become of each deploy target, and `get_deploy` on a `deploy_id` for a deploy that failed. A rollout that has ended does not resume: what it left is a new rollout, or a deploy if one deploy target is left.

To stop a rollout, call `stop_rollout`, only when the user asks. Tell them first that the deploy under way runs to its end, that the deploy targets after it are released and never deployed to by this rollout, and that `cancel_deploy` is what ends the deploy under way. When `create_deploy` is refused because a rollout has the deploy target locked, tell the user which rollout; do not stop it to get past the lock unless they ask.

These need the `deploy` scope. Without it, describe the rollout for the user to start from the application's page in launchbay: **Deploy to all**, or **New Deploy** with several deploy targets picked.
