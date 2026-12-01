# Issue tracker: GitHub

Issues and specs for this repo live in GitHub Issues at
`https://github.com/launchbay-deploy/launchbay/issues`. Use the `gh` CLI for
all operations, and pass `-R launchbay-deploy/launchbay` (or the matching
`repos/launchbay-deploy/launchbay/...` path for `gh api`), so commands work
from any clone whatever its `origin` points at.

## Conventions

- **Feature = parent issue.** A feature that spans several tickets is one
  issue holding the spec in its body, with each ticket as a **sub-issue** of
  it. A small change is a single standalone issue.
- **Create an issue**: `gh issue create -R launchbay-deploy/launchbay --title "..." --body-file -`
  with a heredoc for the body. Add `--parent <n>` to create it as a sub-issue.
  Titles are plain; do not prefix them with numbers.
- **Ticket body**: *What to build*, the reasoning, then a checklist of
  acceptance criteria. No `Status:` or `Blocked by:` lines; those are native
  GitHub fields (below).
- **Read an issue**: `gh issue view <n> -R launchbay-deploy/launchbay --comments`.
- **List issues**: `gh issue list -R launchbay-deploy/launchbay --state open --json number,title,labels,assignees`
  with `--label` filters as needed.
- **Sub-issues**: `gh issue create --parent <parent> ...`, or
  `gh issue edit <parent> --add-sub-issue <child>` afterwards.
- **Blocking** uses GitHub's native issue dependencies:
  `gh api --method POST repos/launchbay-deploy/launchbay/issues/<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`,
  where `<blocker-db-id>` is the blocker's numeric database id
  (`gh api repos/launchbay-deploy/launchbay/issues/<n> --jq .id`), not its
  `#number`. A ticket is unblocked when every blocker is closed. Never encode
  blocking as prose.
- **Triage state** is a label from `triage-labels.md`, one at a time. Remove
  the previous role label when applying the next
  (`gh issue edit <n> --add-label ... --remove-label ...`).
- **Comments**: `gh issue comment <n> --body "..."`. The thread, oldest
  first, is the conversation history.
- **Close**: done work is closed by merging its PR (see the lifecycle in the
  root `CLAUDE.md`). `wontfix` means the `wontfix` label plus
  `gh issue close <n> --reason "not planned"`.
- **Order within a feature** is the sub-issue order on the parent. Prefer the
  blocked-by graph when they disagree.

Everything in this repo is public. Never put client names, client data,
private URLs or credentials in an issue, a comment or a PR.

## When a skill says "publish to the issue tracker"

1. For a multi-ticket feature, create the parent issue with the spec first.
2. Create one issue per ticket with `--parent`, in dependency order, so each
   blocker exists before the issues it blocks; then add the `blocked_by`
   edges.
3. Report the resulting `#<n>` numbers and URLs back to the user.

## When a skill says "fetch the relevant ticket"

`gh issue view <n> -R launchbay-deploy/launchbay --comments`. The user will
normally pass the number or the URL directly.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external
PRs as feature requests; `/triage` reads this flag.)_ Outside pull requests
are not accepted yet; see `CONTRIBUTING.md`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be
either: resolve with `gh pr view 42` and fall back to `gh issue view 42`.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as
tickets.

- **Map**: an issue labelled `wayfinder:map`, holding the Notes /
  Decisions-so-far / Fog body.
- **Child ticket**: a sub-issue of the map, labelled `wayfinder:<type>`
  (`research`/`prototype`/`grilling`/`task`), with the question in the body.
- **Blocking**: native dependencies, as above.
- **Frontier**: the map's open sub-issues, minus any with an open blocker
  (`issue_dependencies_summary.blocked_by > 0`) or an assignee; first in map
  order wins.
- **Claim**: `gh issue edit <n> --add-assignee @me`, the session's first write.
- **Resolve**: `gh issue comment <n> --body "<answer>"`, then
  `gh issue close <n>`, then append a context pointer (gist + link) to the
  map's Decisions-so-far.

## History

Before 2026-09-11 issues lived as markdown under `.scratch/<feature>/`; from
then until 2026-12-01 they lived in a private Linear workspace. Open issues
were migrated here on 2026-12-01. Older references to `TH-<n>` identifiers
point at that workspace and cannot be followed.
