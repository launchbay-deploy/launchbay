---
status: accepted
date: 2026-11-12
---

# A rollout creates each deploy at its turn and locks the targets it has not reached

Deploying one version to several deploy targets in order was first done by the page: "Deploy to all" created a deploy, waited for it, and created the next. Leaving the page ended it, nobody else could see it, and no API or MCP client could ask for it. We decided to make it something the server owns, a **rollout**: one version of one application, an ordered list of deploy targets, a mode (one at a time or all at once) and what to do when a deploy does not succeed.

A rollout does not create its deploys when it is created. It records its deploy targets and creates each deploy when that target's turn comes. Until the rollout is finished with a target, the target is **locked**: nothing but the rollout can deploy to it.

The terms are in `backend/CONTEXT.md`, under Rollouts.

## Why deploys are created at their turn

A great deal is decided when a deploy is created: target variables get their values, secrets are pinned, deployment requirements are judged, the target is checked against the dimension group. Creating every deploy up front would decide all of that for prod at the moment dev starts, so a target variable corrected twenty minutes into a rollout would not reach the targets still ahead. It would also need a new deploy status for "waiting for its turn", which every reader of a deploy's status would have to learn, and it would make a target count as having a deploy in flight for as long as the targets before it take.

Created at its turn, a rollout's deploy is an ordinary deploy in every respect but one: it says which rollout made it.

The cost is that a deploy can be refused when its turn comes, long after the rollout was accepted. Two things keep that rare. Every deploy target is checked when the rollout is created, with the checks a deploy's preflight runs, and the rollout is refused whole if any would be refused. And the lock keeps anyone else from deploying to a target the rollout has not reached. What is left is configuration changed during the rollout, which is the case where judging late is the point.

## Why a lock

Without one, a rollout on its way to prod can find prod taken by someone else's deploy, or two rollouts over the same targets can interleave, the later version arriving on dev while the earlier one is still heading for prod. Refusing a second rollout on the same application would prevent the second and not the first, and would refuse rollouts that share nothing.

A deploy target is locked from the moment its rollout is created until the rollout's deploy to it has ended, or the rollout has ended without reaching it. So targets come free one by one as the rollout moves on: dev is not held for the forty minutes the rest takes. A rollout that is stopped or fails releases everything it had not reached at once, which is what lets someone stop a rollout and deploy a fix to prod without waiting for the deploy under way on staging.

A forced deploy does not get past a lock. Forcing sets aside deployment requirements and nothing else.

## Considered options

- **Leave it to the page.** What shipped first. Rejected for the reasons in the first paragraph.
- **Every deploy belongs to a rollout**, a single deploy being a rollout of one. One path instead of two, but it changes every existing client of deploy creation for nothing they asked for. A deploy belongs to at most one rollout, and most belong to none.
- **Create every deploy up front, with a waiting status.** Rejected above.
- **Resume a rollout that stopped or failed.** Rejected: a rollout that has ended is over, and what is left is a new rollout over the targets still behind. The states only go forward, and two attempts are two records.
- **Wait for a target that is taken** instead of treating it as refused. Rejected: there is no natural limit on how long to wait, and someone else deploying to the next target is when a person should look.
- **Stages**, such as dev, then staging, then every prod target together. Likely to come. Left out until someone needs it, since it needs a way to say what is grouped with what.
- **The server works out the order** from the dimension group. Rejected: the order is the caller's to give, and the server follows it without checking it against anything. A client that wants the declared order asks the dimension group for it, as the UI does.

## Consequences

- Stopping a rollout and cancelling a deploy are two actions. Stop leaves the deploy under way alone. Cancelling that deploy does not stop the rollout: it is that target's deploy not succeeding, and the rollout's on-failure setting decides what follows.
- An all-at-once rollout cannot be stopped, and can only continue past a failure: every deploy exists by the time the request returns.
- A rollout names every value. It never leaves a rotating dimension's value for Launchbay to choose, so what it locks is a plain list of deploy targets.
- While a rollout has targets ahead of it, retiring an open value among them, reassigning the application's dimension group and deleting the version it is deploying are refused. Deleting the application deletes its rollouts with everything else it owns.
- Every deploy a rollout creates is recorded as started by whoever created the rollout, through the connected app they used, however much later it is created. Their right to deploy is checked once, when the rollout is created, and not again at each turn: a rollout is one request, allowed or refused as a whole, and losing a role, a grant or an API key afterwards does not end a rollout already running. Stopping the rollout does. Only a creator who no longer exists is refused, since a deploy has to be started by someone.
- Moving a rollout forward has to survive the API restarting, so it is the worker's job and not something a request holds open. The worker looks at every rollout that has not ended every couple of seconds and decides what is due from what is recorded, rather than being told when a deploy ends: a deploy ends in several places, and a signal missed at any of them would leave a rollout waiting for ever.
