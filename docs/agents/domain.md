# Domain Docs

How the engineering skills should consume this repo's domain documentation when exploring the codebase.

## Before exploring, read these

- **`CONTEXT-MAP.md`** at the repo root: it points at one `CONTEXT.md` per context. Read each one relevant to the topic.
- **`backend/CONTEXT.md`** / **`frontend/CONTEXT.md`**: the per-context glossaries.
- **`adr/`**: read ADRs that touch the area you're about to work in.

If any of these files don't exist, **proceed silently**. Don't flag their absence; don't suggest creating them upfront. The `/domain-modeling` skill creates them lazily when terms or decisions actually get resolved.

Note that `CLAUDE.md` files are a separate thing and already exist at the root and in each context. Those carry *directives* (how to write code here); `CONTEXT.md` carries *vocabulary* (what the words mean). Don't merge them.

## File structure

This is a multi-context repo. The contexts are the two deployable components,
`backend/` (Go API, worker, satellite, seeder, CLI) and `frontend/` (React admin UI).
They are not `src/<context>/` directories - the layout is:

```
/
├── CONTEXT-MAP.md          ← points at both contexts
├── adr/                    ← system-wide decisions
├── backend/
│   ├── CLAUDE.md           ← directives (exists)
│   └── CONTEXT.md          ← Go domain glossary
└── frontend/
    ├── CLAUDE.md           ← directives (exists)
    └── CONTEXT.md          ← UI domain glossary
```

## ADR layout

ADRs live in `adr/` at the repo root, **not** `docs/adr/`, and they are grouped by
topic rather than numbered sequentially:

```
adr/
├── authentication/
│   ├── api-key.md
│   ├── authorization.md
│   └── user-auth.md
├── step-sequences/
│   └── step-sequence.md
└── execution-engine/
```

So an ADR is referenced by its path (`adr/authentication/user-auth.md`), not by an
`ADR-0007`-style id. There is currently no context-scoped ADR directory; all
decisions are system-wide. If per-context decisions become useful, add
`backend/docs/adr/` or `frontend/docs/adr/` and record that here.

`docs/` at the root is longform documentation (`WORKER_ARCHITECTURE.md`,
`DEPLOY_LOGGING.md`, …), not ADRs. Read it for background, but it is not the
decision record.

## Use the glossary's vocabulary

When your output names a domain concept (in an issue title, a refactor proposal, a hypothesis, a test name), use the term as defined in the relevant `CONTEXT.md`. Don't drift to synonyms the glossary explicitly avoids.

If the concept you need isn't in the glossary yet, that's a signal: either you're inventing language the project doesn't use (reconsider) or there's a real gap (note it for `/domain-modeling`).

## Flag ADR conflicts

If your output contradicts an existing ADR, surface it explicitly rather than silently overriding, naming the ADR by its path:

> _Contradicts `adr/authentication/authorization.md`, but worth reopening because…_
