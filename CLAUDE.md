# Repository layout

This is a monorepo. Both components are versioned and released together: the
frontend's API client is generated from the backend's OpenAPI document, so
`launchbay-frontend:X` is by construction the frontend for `launchbay:X`.

```
backend/    Go API, worker, satellite, seeder and CLI. See backend/CLAUDE.md.
frontend/   React/Vite admin UI. See frontend/CLAUDE.md.
hacking/    Local k3d environment that deploys both. See hacking/README.md.
adr/        Architecture decision records.
docs/       Longer-form documentation.
scripts/    Postgres init helpers used by docker-compose.yml.
```

Directory-specific directives live in each component's own `CLAUDE.md`. Keep
backend rules in `backend/CLAUDE.md` and frontend rules in
`frontend/CLAUDE.md` rather than here, so they apply where the code is.

# Cross-component changes
- The backend's OpenAPI document is the contract between the two. `frontend/openapi.json` and `frontend/src/generated/` are generated from it and are never hand-edited.
- Changing the API surface means regenerating both, in the same commit as the backend change: `cd backend && go run ./cmd/openapi -o ../frontend/openapi.json`, then `cd frontend && npm run generate-client`. CI fails the build if the committed spec differs from what the code produces.

# Ignore files
- Each component owns its own `.dockerignore`. Keep root-level ignore patterns anchored (`/name`, not `name`) - an unanchored pattern matches at any depth and will silently swallow files in `backend/` or `frontend/`.

# Agent skills

## Issue tracker

Issues live in GitHub Issues at `launchbay-deploy/launchbay`, accessed with
`gh`. The repo is public: no client names, client data or private URLs in
issues, comments or PRs. See `docs/agents/issue-tracker.md`.

## Issue lifecycle

Every change tied to an issue: assign it to yourself
(`gh issue edit <n> --add-assignee @me`) as your first write, before any
code; put `Closes #<n>` in the PR description (one line per issue the PR
delivers); GitHub closes the issue when the PR is merged. This holds for
subagents too; put these steps in their prompts.

A parent issue is closed by hand once its last sub-issue is closed.

## Triage labels

The five default triage labels, as-is (`needs-triage`, `needs-info`,
`ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

## Domain docs

Multi-context: `CONTEXT-MAP.md` at the root points at `backend/CONTEXT.md` and
`frontend/CONTEXT.md`. ADRs live in `adr/`, grouped by topic. See
`docs/agents/domain.md`.
