# Rollouts

A **rollout** takes one version of one application to several of its deploy targets, in an order you give. It is one request, and one thing to look at afterwards, where several deploys made one by one would be several of each.

A rollout does not replace the deploy. To put a version on one deploy target, create a deploy. A deploy made on its own belongs to no rollout, and everything about deploys works as it did.

This is the reference for creating, reading and stopping rollouts: the request, what is checked and when, and how a rollout ends.

## Creating one

`POST .../application-groups/{app_group_id}/applications/{application_id}/rollouts`

```json
{
  "version_id": "0b9c6a0e-6a55-4d0e-9d2b-0d9f3c1a7e11",
  "targets": [
    { "environment": "dev" },
    { "environment": "staging" },
    { "environment": "prod" }
  ],
  "mode": "one_at_a_time"
}
```

| Field | |
|---|---|
| `version_id` | The version to deploy. One version for the whole rollout. |
| `targets` | The deploy targets, **in the order the rollout takes them**. At least two, none twice. Each is a full deploy target, as for a deploy: a value for every dimension that applies to it. |
| `mode` | How the rollout goes through its targets. See [modes](#modes). Required. |
| `on_failure` | What the rollout does when a target's deploy does not succeed. See [on failure](#on-failure). Optional. |
| `force` | `{ "reason": "..." }`. Forces every deploy of the rollout past the deployment requirements that refuse it. See [forcing](#forcing). Optional. |

It answers `201` with the rollout.

### The order is yours

The rollout follows `targets` in the order they are written, and checks that order against nothing. If dev should go before prod, write dev before prod.

A dimension group declares its values in an order, such as `dev`, `staging`, `prod`, and that is usually the order wanted. Read it from the dimension group; the list of valid combinations (`GET .../dimension-groups/{id}/all-valid-combinations`) comes in that order, as does `list_deploy_targets` through MCP. The Launchbay UI sends its targets in it.

### Every value is named

A deploy may leave out a rotating dimension's value and have Launchbay pick the next one. A rollout may not: each of its targets names every value, a rotating dimension's included. To roll out to every value of a rotating dimension, list each as a target of its own.

An open dimension takes any value in DNS label form, as for a deploy, including one never deployed to.

## What is checked, and when

**When the rollout is created**, every target is put through everything creating its deploy would put it through. If any target would be refused, the whole rollout is refused, **nothing is deployed**, and the error names each such target and why. A target is refused when:

- it is not a valid combination of the application's dimension group, or leaves a dimension out;
- a deployment requirement refuses the version there, and the rollout does not force;
- it already has a deploy that has not finished;
- another rollout has it [locked](#locked-deploy-targets);
- a [deploy freeze](deployment-requirements.md#deploy-freezes) covers it;
- a step reads a target variable, secret or other template variable that has no value for it.

**When each deploy is created**, it is checked again, as any deploy is. A rollout names its targets up front, but its deploys come into being one by one, and everything that is decided when a deploy is created is decided then: the values of its target variables, the secrets it pins, whether a deployment requirement refuses it. A target whose deploy is refused at that point is marked `refused` with the reason.

Each deploy is an ordinary deploy. It is listed with the application's other deploys, has its own steps and log, and can be cancelled like any other. It says which rollout made it, in `rollout.id`, and it is recorded as started by whoever created the rollout, through the connected app they used if they used one. Whether they may deploy is checked when the rollout is created, not again at each deploy: a grant or API key revoked afterwards does not end a running rollout. Stop it to end it.

## Modes

| `mode` | |
|---|---|
| `one_at_a_time` | Each target's deploy is created only when the deploy to the target before it has finished. With `on_failure` `stop`, a version that breaks dev never reaches prod. |
| `all_at_once` | Every deploy is created straight away, in the rollout's order, and they run alongside each other. The order decides the order the deploys are created and listed in, not which finishes first. |

There is no default: say which.

## On failure

`on_failure` says what the rollout does when a target's deploy fails, is cancelled, or is refused when its turn comes.

| `on_failure` | |
|---|---|
| `stop` | The rollout ends there, as `failed`. The targets after it are left as they were, and are `not_reached`. What `one_at_a_time` gets when `on_failure` is left out. |
| `continue` | The rollout goes on to the next target, and ends as `failed` once it has been through them all. The only choice for `all_at_once`, where nothing is waiting on anything, and what that gets when `on_failure` is left out. |

A rollout never waits for a target. Its targets are [locked](#locked-deploy-targets), so nobody else's deploy can be in its way; but anything else that refuses a deploy when its turn comes, such as a deployment requirement or a deploy freeze added since the rollout started, is a refusal, and `on_failure` decides what follows.

Cancelling a rollout's deploy is not stopping the rollout. The deploy ends as cancelled, which is a deploy that did not succeed, and `on_failure` decides: with `stop` the rollout ends there, with `continue` it goes on.

## Stopping one

`POST .../applications/{application_id}/rollouts/{rollout_id}/stop`, with no body.

Stopping tells a `one_at_a_time` rollout to create no more deploys. **The deploy under way is not cancelled.** It runs to its end, and the rollout is `stopping` until it has. The targets after it are never deployed to by this rollout. `stopped_by` records who asked.

- With no deploy under way, the rollout ends at once.
- If the deploy under way was for the rollout's last target, nothing was left to start, and the rollout ends as that deploy does: `succeeded` if it succeeds.
- To end the deploy under way as well, cancel that deploy.

A stopped rollout does not resume. An `all_at_once` rollout cannot be stopped, since every deploy it makes was created when it was; nor can a rollout that has ended, or one already stopping.

## Locked deploy targets

From the moment a rollout is created, each of its deploy targets is **locked**: nothing but that rollout can deploy to it. A deploy made on its own is refused, forced or not, and so is another rollout that names it. The refusal names the rollout.

A target is locked until the rollout is finished with it:

- when the rollout's deploy to the target has ended, however it ended, the lock is released. A target the rollout is deploying to is locked for as long as that deploy takes;
- when the rollout is **stopped**, every target it has not reached is released at once, without waiting for the deploy under way. That is how to get a fix onto prod past a rollout still on staging: stop the rollout, then deploy. The target that deploy is on stays locked until it has ended;
- when the rollout ends early, as `failed` with `on_failure` `stop`, the targets it did not reach are released.

So a rollout's targets come free one by one as it moves on, and two rollouts of one application can run together as long as they share no target.

The application says what is locked: `locked_targets` in `GET .../applications/{application_id}` lists each locked deploy target with the `rollout_id` that has it. A deploy's preflight reports a locked target as not valid, with the same message.

While a rollout has targets locked, three other things are refused with `409`, naming the rollout:

- deleting the version it is deploying;
- reassigning the application to another dimension group;
- retiring an open value one of those targets carries.

Once the rollout has ended they go through. Stopping it ends it as soon as its deploy under way has finished.

## How a rollout ends

| `status` | |
|---|---|
| `running` | Some target has not been dealt with, or its deploy has not finished. |
| `stopping` | It was told to stop and its deploy under way has not finished. |
| `succeeded` | Every target's deploy succeeded. |
| `stopped` | It was stopped with targets left. `ended_reason` says by whom and before which target. |
| `failed` | A deploy did not succeed: the one the rollout ended at, with `on_failure` `stop`, or at least one of them, with `continue`. `ended_reason` names the targets and what became of each. |

A rollout that has ended is over. To deploy to the targets a failed or stopped rollout left behind, create a new rollout, or a deploy if there is one.

Each of the rollout's targets has a `state`:

| `state` | |
|---|---|
| `waiting` | Its turn has not come. |
| `started` | Its deploy was created. `deploy.id` and `deploy.status` say which and how it is going. |
| `refused` | Its deploy was refused when its turn came. `refused_reason` says why. |
| `not_reached` | The rollout ended before its turn. |

A rollout is moved on by Launchbay's worker, not by the request that created it or by anyone watching it. Its status may trail its last deploy by a couple of seconds.

## Forcing

A rollout with `force` sends its reason with every deploy it creates, exactly as forcing a deploy does. It is allowed only on an application that allows forced deploys, and it sets aside deployment requirements and nothing else. A deploy is marked forced only when a requirement was in fact set aside for it, so in a forced rollout over dev and prod where only prod has a rule, only the prod deploy is marked. See [forced deploys](deployment-requirements.md#forced-deploys).

## Reading them

- `GET .../applications/{application_id}/rollouts` lists the application's rollouts, newest first, paginated with `limit` and `offset`.
- `GET .../applications/{application_id}/rollouts/{rollout_id}` returns one, with its targets in order.

Deleting an application deletes its rollouts with everything else it owns. Deleting a version or a single deploy leaves the rollout, which then no longer names it.

## Through MCP

`create_rollout`, `get_rollout`, `list_rollouts` and `stop_rollout` are the same four operations, with the same checks. `create_rollout` takes `application`, `version`, `deploy_targets`, `mode` and optionally `on_failure` and `force`. Use it when someone wants a version on more than one deploy target, and `create_deploy` when they want it on one. Prefer `one_at_a_time` unless they ask for everything at once, and give the deploy targets in the order `list_deploy_targets` returns them unless they give another.

`get_application` gives each deploy target a rollout has locked a `locked_by_rollout`, the one it is deploying to now included. `create_deploy` to one is refused; if the person wants a deploy to a target the rollout has not reached, `stop_rollout` releases those, and it says so before doing it since the rollout does not resume.
