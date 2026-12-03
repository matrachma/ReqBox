# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues in `matrachma/ReqBox`. Use the `gh` CLI's **REST** interface (`gh api`) for every operation.

Don't use `gh issue` or `gh pr`: they go through GitHub's GraphQL API, which Claude Code cloud sessions block. `gh api` works there and on a local machine alike, so these commands are the same everywhere.

## Conventions

Placeholders: `<n>` is the issue number. `R=repos/matrachma/ReqBox` is shorthand below; write the path out in full or set the variable first.

- **Create an issue**: `gh api $R/issues -f title="..." -f body="..." -f 'labels[]=needs-triage'`. For multi-line bodies, write the body to a file and pass `-F body=@file.md`.
- **Read an issue**: `gh api $R/issues/<n> --jq '{number, title, body, state, labels: [.labels[].name], assignees: [.assignees[].login]}'`, then `gh api "$R/issues/<n>/comments?per_page=100" --jq '[.[] | {user: .user.login, body}]'`.
- **List issues**: `gh api "$R/issues?state=open&per_page=100&page=1" --jq '[.[] | select(.pull_request | not) | {number, title, body, labels: [.labels[].name]}]'`. Filter with `&labels=a,b` (comma means AND). This endpoint also returns PRs; the `select` drops them. Page with `&page=N` until a page comes back short; don't rely on `--paginate`.
- **Comment on an issue**: `gh api $R/issues/<n>/comments -f body="..."`
- **Apply a label**: `gh api $R/issues/<n>/labels -f 'labels[]=ready-for-agent'` (repeat `-f 'labels[]=...'` for several).
- **Remove a label**: `gh api -X DELETE $R/issues/<n>/labels/<label>` (URL-encode names containing `:` or spaces, e.g. `wayfinder%3Amap`).
- **Close**: comment first if there is a reason to give, then `gh api -X PATCH $R/issues/<n> -f state=closed` (add `-f state_reason=not_planned` for wontfix).

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using REST:

- **Read a PR**: `gh api $R/pulls/<n>` plus `gh api "$R/issues/<n>/comments?per_page=100"`; for the diff, `gh api $R/pulls/<n> -H 'Accept: application/vnd.github.diff'`.
- **List external PRs for triage**: `gh api "$R/pulls?state=open&per_page=100" --jq '[.[] | select(.author_association | IN("CONTRIBUTOR","FIRST_TIME_CONTRIBUTOR","FIRST_TIMER","NONE")) | {number, title, body, labels: [.labels[].name], author: .user.login}]'`.
- **Comment / label / close**: the issue endpoints above work on PR numbers; close with `gh api -X PATCH $R/pulls/<n> -f state=closed`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be either: `gh api $R/issues/42` answers for both, and a `pull_request` key in the result means it's a PR.

## When a skill says "publish to the issue tracker"

Create a GitHub issue with the create command above.

## When a skill says "fetch the relevant ticket"

Read the issue and its comments with the read commands above.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Notes / Decisions-so-far / Fog body. `gh api $R/issues -f title="..." -F body=@map.md -f 'labels[]=wayfinder:map'`.
- **Child ticket**: an issue linked to the map as a GitHub sub-issue: `gh api $R/issues/<map>/sub_issues -F sub_issue_id=<child-db-id>`. Where sub-issues aren't enabled, add the child to a task list in the map body and put `Part of #<map>` at the top of the child body. Labels: `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: GitHub's **native issue dependencies**, the canonical, UI-visible representation. Add an edge with `gh api --method POST $R/issues/<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`. `<…-db-id>` is the issue's numeric **database id** (`gh api $R/issues/<n> --jq .id`, _not_ the `#number` or `node_id`). GitHub reports `issue_dependencies_summary.blocked_by` (open blockers only, the live gate). Where dependencies aren't available, fall back to a `Blocked by: #<n>, #<n>` line at the top of the child body. A ticket is unblocked when every blocker is closed.
- **Frontier query**: list the map's open children (`gh api "$R/issues/<map>/sub_issues?per_page=100"`, or the task list in the map body), drop any that are closed, have an open blocker (`issue_dependencies_summary.blocked_by > 0`, or an open issue in the `Blocked by` line) or an assignee; first in map order wins.
- **Claim**: `gh api $R/issues/<n>/assignees -f "assignees[]=$(gh api user --jq .login)"`, the session's first write.
- **Resolve**: `gh api $R/issues/<n>/comments -f body="<answer>"`, then `gh api -X PATCH $R/issues/<n> -f state=closed`, then append a context pointer (gist + link) to the map's Decisions-so-far (`gh api -X PATCH $R/issues/<map> -F body=@map.md`).
