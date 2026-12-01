---
status: accepted
date: 2026-09-11
---

# Secret values are resolved on the satellite, never held by the control plane

Deploy steps need credentials, and until now the only way to hand a container
a credential was to inline it into the step spec, where it was copied onto
every deploy record and rendered into logs. We decided that secret **values**
are resolved at execution time by whichever process runs the step, and that
the control plane (API and worker) never persists, transmits in a job payload,
or logs a value. For a decentralized backend, one only satellites can reach, the
control plane never sees the value at all. For a centralized backend, one the
control plane can read, the value exists there only inside the request that
serves it to a satellite, or inside a worker-run step while it executes.

The worker renders a step sequence with every `{{ secrets.NAME }}` replaced by
an opaque token and ships a token-to-(backend, key) map. The satellite fetches
values, substitutes tokens, and masks every substituted value in the output it
streams back. Centralized values are fetched from the API with a short-lived
job token that serves only that job's tokens while the job runs.

## Considered options

- **Control-plane resolution**: the worker resolves values and puts them in
  the job payload, as ordinary step inputs travel today. Simpler, and it is
  what every step input does now. Rejected because it makes Launchbay the
  custodian of every tenant credential, and in a hosted deployment that is
  the first question a security review asks. The satellite already runs inside
  the tenant's infrastructure, so most credentials never need to leave it.
- **Satellite-side only, no centralized backends**: rejected because steps that
  run in the worker, such as the GitHub Actions step, have no satellite, and
  because a hosted product needs a built-in store for users with no secret
  manager of their own.

## Consequences

- Secret backends carry two independent properties: the **type** is writable
  or not and verifiable or not; the **instance** is centralized or
  decentralized. A secret can be created (value written by Launchbay) only in
  a writable type on a centralized instance; otherwise it can only be
  registered. Kubernetes Secret is deliberately not writable.
- Worker-run steps may reference centralized backends only, checked when the
  step sequence is saved.
- `{{ secrets.NAME }}` is rejected in `if` conditions and input defaults,
  since those are evaluated or persisted in the control plane.
- Masking is by exact match on substituted values and is done by whichever
  process holds the plaintext. It is imperfect for values a container
  transforms before printing.
- The existing habit of logging the full variable map and rendered spec in
  the worker and the satellite must stop, because tokens are harmless but the
  habit is not.
- The deploy record stores the names, scopes and backends each reference
  resolved from, never values or keys.
