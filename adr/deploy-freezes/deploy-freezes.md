---
status: accepted
date: 2026-12-22
---

# A deploy freeze is its own thing, and a forced deploy does not get past it

We wanted to be able to say "no deploys to prod in us-east right now", for example over Christmas. That is a **deploy freeze**: a record on an application that names deploy targets by dimension values, with a reason. While it exists, no deploy to a deploy target it covers can be created. The term is in `backend/CONTEXT.md`.

It is not called a lock, because a deploy target is already "locked" when a rollout has claimed it, and the two end in different ways: a lock comes free by itself, and a freeze only when someone lifts it.

## Considered options

- **Another deployment requirement type.** The matching is the same, but a requirement judges a version, can be set aside by a forced deploy, and is one part of a document saved whole, so it records neither who added it nor when. A freeze refuses every version, for a reason worth showing.
- **Letting a forced deploy past, with a reason.** Rejected. A freeze is lifted by the same people who could force, so nobody is stuck, and lifting it to ship a fix is a deliberate act everyone can see.
- **One freeze for many applications**, on the dimension group or the organization. Left out: the need was per application. Freezing twenty applications takes twenty freezes.
- **An end date.** Left out until someone asks. A freeze is lifted by hand.
- **Editing a freeze.** Left out: lifting and creating another keeps its author, time and reason true of what it covers.

## Consequences

- There are no access controls yet, so any member can lift a freeze. It prevents accidents, not intent.
- A freeze is judged when a deploy is created. A deploy already created runs to its end, and so does the one a rollout has under way. A rollout's later deploy to a frozen target is refused at its turn, and its on-failure setting decides what follows, as for any other refusal.
- Creating a freeze takes the application's row lock, which creating a deploy or a rollout also takes before looking for freezes, so neither can miss the other.
- A freeze naming a dimension or value the dimension group does not have is refused, since it would cover nothing and look as though it did. Editing or reassigning the group can still leave one naming what is gone, as it can a deployment rule; the reassign preview says so.
- When a deploy leaves a rotating dimension's value out, picking one ignores freezes, as it ignores rollouts' locks. If the value picked is frozen, the deploy is refused; name another.
