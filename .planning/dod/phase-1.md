# Definition of Done — Phase 1: skeleton and GitHub queue

Derived from `.planning/PLAN.md` (Principles, Data sources 2–6, Approval model, Config,
Phase 1). The plan stays the reference; this file only lists how phase 1 is checked.

## Criteria

1. **Module and command.** `go build ./...` compiles every package and
   `go build -o kiu ./cmd/kiu` produces the `kiu` binary. Go module
   `github.com/1801-DevTeam/kiucli`. Standard library only (the plan allows a minimal TUI
   dependency only later, if the phase 3 ANSI renderer proves insufficient). MIT licence
   file present and unchanged.
2. **Config.** `$XDG_CONFIG_HOME/kiu/config.toml` (default `~/.config/kiu/config.toml`)
   is loaded when present; a missing file means defaults. Keys: owners, repo
   include/exclude, deploy workflow (its file name, e.g. `deploy.yml`: the plan's
   fallback endpoint `actions/workflows/{file}/runs` needs it), approval comment rule (off by default), stale
   threshold, refresh interval (default 60 s, minimum 30 s enforced), request budget (default 60),
   active-repo window (default 3 days, max 30), repo limit (default 30). Default owners:
   the `gh` user's login plus `gh api user/orgs`. Invalid config gives a clear error with
   the offending key. No tokens are read from or written to config.
3. **`gh` wrapper.**
   - Missing `gh` and logged-out `gh` produce distinct, clear errors (exit code ≠ 0).
   - Every call has a timeout (context) and runs `gh` without a shell.
   - Allow-list: only `gh api` with method GET on endpoints built from constant
     templates plus validated owner/repo/branch/workflow names, or `gh api graphql` with
     a query from a constant (a guard rejects any text containing `mutation`). Names are
     validated against GitHub's allowed characters; anything else is rejected before
     `gh` is started. No file content or hook payload is passed as an argument.
   - Tests cover: rejected method, rejected endpoint, rejected names (path traversal,
     `?`, spaces, leading `-`), rejected mutation, missing `gh`, logged-out `gh`, timeout.
     Tests use a fake executor, never the real `gh`.
4. **Pull requests.** One GraphQL query per owner, paginated as in the plan
   (repositories by `pushedAt`, limit N; first 20 open PRs per repo;
   `latestOpinionatedReviews(first: 100)` with `commit.oid`; last 20 comments with author
   and association; head SHA, mergeable, checks rollup). When a limit is hit the result
   carries "showing X of Y"; `totalCount` > 100 reviews makes approval *unknown*.
5. **Approval evaluation** (pure function, table-driven tests):
   - approved for head only when ≥ 1 latest review is APPROVED on the head SHA and no
     latest review is CHANGES_REQUESTED, regardless of order;
   - approval on an older commit → *approval stale*;
   - optional comment rule: allow-list of logins, or OWNER/MEMBER/COLLABORATOR when the
     list is empty; body must contain the configured SHA pattern with the head SHA
     (the full 40-character SHA, no prefixes); the latest matching comment of that author for that SHA
     wins, so a later rejection revokes an approval; comments from other authors or for
     other SHAs never count.
6. **Ready rule** (pure function, tests): ready only when checks are green, approval is
   satisfied for the head SHA, mergeable is MERGEABLE, and the base-branch deploy is
   green or not configured. Tests: running, failed, cancelled, unknown, stale approval,
   CONFLICTING/UNKNOWN mergeable, deploy failed/running/unknown, latest refresh of an
   input failed or skipped by budget → never ready.
7. **Actions, runners, deploys.**
   - Per active repo one `actions/runs?per_page=30` call, filtered locally for
     queued/in_progress and for the latest deploy-workflow run on the default branch;
     fallback `actions/workflows/{file}/runs?branch=<b>&per_page=1` when the deploy run
     is not in the page; one such call per distinct non-default PR base branch.
   - Full page whose oldest run is still queued/in_progress → "may be incomplete".
   - Runners: one call per owner, `per_page=100`, "showing 100 of N"; 403/404 → "no
     access", never "0 runners". Runners per repo only when configured.
   - Deploy states: running / failed / cancelled / green / none / unknown.
8. **Request budget and back-off.**
   - Hard cap per refresh (default 60 REST calls); calls ordered by priority (repos with
     open PRs first); repos beyond the cap are "not refreshed" and their data unknown.
   - HTTP 429, a rate-limit 403 (no quota left, `Retry-After`, or a rate-limit message;
     any other 403 is a permission error, see runners) or `X-RateLimit-Remaining` below
     10 % on REST or GraphQL → back-off doubling the
     interval up to 15 min; reset time and remaining quota exposed for display.
   - Tests on recorded 403 and 429 responses and on budget exhaustion.
9. **Errors.** Every section carries its own error and the age of its last good data;
   an error never shows as an empty result.
10. **Output.** `kiu --once` prints a plain-text snapshot; `kiu --json` prints the same
    snapshot as JSON. All text from GitHub is sanitised (control characters and escape
    sequences stripped) in `--once`; `--json` relies on JSON escaping. Tests for both,
    including a payload with ANSI escapes.
11. **Tests without network.** Unit tests use recorded JSON fixtures under `testdata/`;
    `go test ./...` passes with the network disabled and without `gh` installed.
12. **CI.** GitHub Actions workflow on push and pull request: `gofmt` check, `go vet`,
    `go test ./...`, and an import check that fails if any package imports `net`,
    `net/http`, `net/rpc`, `net/smtp`, `net/mail`, `crypto/tls`, `golang.org/x/net/...`
    or any package that transitively imports them (checked with `go list -deps`).
    Actions pinned by commit SHA, `permissions: contents: read`.
13. **Read-only and local.** No code path writes to GitHub; no network connection other
    than the `gh` child process; no telemetry or update check.
14. **Public repository hygiene.** English code, comments and docs; no internal names,
    hosts, people or agent instruction files; no secrets.

## Verification

- `gofmt -l .` empty, `go vet ./...` clean, `go test ./...` green (with `-race`).
- Import check script passes locally and in CI.
- Manual smoke test against the real `gh` (read-only) with `--once` and `--json`.

## Out of scope for phase 1

Agent hooks (phase 2), live full-screen renderer (phase 3), README beyond a short
stub, release binaries (phase 4).

## Result

Verified: yes. Review in three rounds; every finding of the third round was fixed (mediated).
