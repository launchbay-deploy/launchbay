---
status: proposed
date: 2026-09-30
---

# Dimension types: fixed, rotating and open

Every dimension used to be a declared list of values, and every deploy
target named one value on every dimension. Two scenarios did not fit: A/B
slots, where each deploy should go to the next slot without the caller
choosing, and per-branch preview environments, where the values cannot be
declared ahead of time. We decided that **each dimension has a type**
(fixed, rotating or open), that **an open dimension's values belong to each
application and come from its deploys, not from the dimension group**, and
that **the group's rules can say where a dimension applies**, so a target
does not need a value on every dimension.

## Open values belong to the application

An open dimension declares no values. A deploy names any value, in DNS label
form. The value becomes an active open value for that application when the
first deploy to it is created, whatever its outcome. Retiring it marks it
retired and removes its current version but keeps its deploys, and deploying
to it again makes it active again.

The alternative was to let deploys add values to the dimension group. We
rejected it for three reasons:

- Groups are shared, so one application's branch would appear as a target
  for every other application on the group.
- Editing a group would come to depend on runtime state.
- "Which branches exist?" is really a question about one application's
  deploys.

Two applications that preview the same branch find each other by listing,
not through shared state.

Rules, target variable entries and deployment requirements never name a
specific open value: a reference to one branch outlives the branch and goes
stale silently, so they are refused when saved. Satellite targets are the
exception: a satellite belongs to the organization, not to a dimension
group, declares its own targets, and a dimension open in one group may be
fixed in another. A satellite may name open values and then takes only the
deploys to the values it names; a value may be a glob, so `*` takes every
value, as does leaving the dimension out. A satellite pinned to one branch
simply stops getting work once nothing deploys to that branch. Steps read the value as
`target.<dimension>`.

The `inputs` namespace was considered as the way to supply the value, and
rejected. The value is a coordinate of the target, and supplying it as an
input would make one value visible in two namespaces.

## Where a dimension applies

"Previews in dev only" needs dev targets to have a branch and prod targets to
have none. The alternative, requiring an open value everywhere (for example
`prod/branch=main`), makes prod's identity depend on the caller typing the
value correctly.

A new rule kind therefore says where a dimension applies. It works for a
dimension of any type ("slots only in prod"). Every consumer of the list of
valid combinations has to accept targets of different shapes as a result:
the grid, the deploy dialog, the MCP tools, target variable resolution and
invalid-combination detection.

A target is judged valid on:

- its fixed and rotating values;
- which dimensions apply to it.

Any value on an open dimension that applies is valid, so a retired branch is
never an invalid combination.

## Rotating, not A/B

A rotating dimension has declared values, and Launchbay picks the next value
when the caller leaves it out. It has two rotation modes:

- **Cycle** (the default) takes the next value in turn, counting from the
  value whose last deploy succeeded most recently. A failed slot is
  therefore retried before the rotation moves on.
- **Fill** takes the first value not already running the version being
  deployed.

A group has at most one rotating dimension. Launchbay refuses to pick while
a sibling target has a deploy that has not finished.

Launchbay does not track which slot is live or takes traffic. A live
pointer is a different concept with its own lifecycle. Steps switch traffic.

## Changing a dimension's type

- Fixed ↔ rotating is free, because the value lists are the same.
- Fixed → open is how an existing dimension such as `branch` migrates. It is
  refused while any rule, target variable entry or deployment requirement
  names a specific value of that dimension. Satellite targets do not block it: a
  satellite may name open values and takes only the deploys to the values it
  names. Existing values become active open values as they are, even when
  they are not in DNS label form, because the format applies to new values
  only.
- Open → fixed is refused while any application has an active open value on
  that dimension, and needs the dimension's values listed. Deploys to a
  retired value that is not in that list become invalid combinations, like
  deploys to any value a fixed dimension no longer declares.

## Every value is a DNS label

Fixed and rotating values were once free text, so a group could list
`dunk, dunk , dink`: a repeat, and a value with a space in it. They are now
held to the open value's form, and each is listed once, so every value a
deploy target can have is in one form, whichever type its dimension is. A
group saved with other values keeps them, and its deploys and targets work as
before; saving it again is refused until they are changed. Values are refused,
never rewritten.

## Not decided here

- Expiry (TTL) of open values, and running `spec.undeploy` when a value is
  retired or expires.
- Finer user control over how rotation picks.
- Server-side fan-out to many targets with a rollout policy.
