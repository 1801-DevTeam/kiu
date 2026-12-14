# kiucli — plan for v0.1

`kiu` is a terminal screen, in the spirit of btop, that shows everything currently
waiting: AI agent sessions waiting on a human, pull requests and their approval state,
GitHub Actions runs and self-hosted runners, and the latest deploy of each default branch.

## Principles

- **Local only.** The binary opens no network connection of its own. GitHub data comes
  only from the user's installed `gh` CLI (`gh api`, read-only calls), using the user's
  existing `gh` login. No telemetry, no update check, no crash reporting, no other host.
- **Read-only.** `kiu` never merges, approves, comments, re-runs or cancels anything.
- **No secrets stored.** No tokens in config or state files.
- **Small.** One Go binary, standard library plus a minimal TUI dependency only if the
  plain ANSI renderer proves insufficient. English code and docs. MIT licence.

## Data sources

1. **Agent sessions (local files).**
   - A tiny `kiu hook` subcommand is registered as a hook command by the user.
   - It reads the event JSON from stdin (Claude Code) or argv (Codex `notify`) and writes
     one state file per session in `$XDG_STATE_HOME/kiu/agents/` (default
     `~/.local/state/kiu/agents/`), directory mode 0700, files 0600.
   - File safety: file names are a hash of the session id (never raw ids or paths);
     kiu refuses to use the directory if it is not owned by the user or is group/world
     writable, never follows symlinks (`O_NOFOLLOW`), writes via a private temp file in
     the same directory plus rename, and deletes only regular files inside that
     directory.
   - Claude Code events (from https://code.claude.com/docs/en/hooks):
     `Notification` (`notification_type` `permission_prompt` → *needs permission*,
     `idle_prompt` → *waiting for input*), `PermissionRequest` → *needs permission*,
     `UserPromptSubmit` → *working*, `Stop` → *turn finished*, `SessionEnd` → remove.
     Stored fields: hashed `session_id`, `cwd`, state, `tool_name` for permission
     requests, timestamp. The displayed text is **synthesised by kiu** from the event type
     and tool name (e.g. "needs permission: Bash"); free text received from the agent
     (`message`, prompt, `last_assistant_message`, `tool_input`) is never persisted.
   - Codex: the `notify` program receives a JSON argument whose only event is
     `agent-turn-complete` (verified against openai/codex `codex-rs/hooks`). Permission
     requests come from Codex hooks, which share Claude Code's stdin shape
     (`PermissionRequest`, `UserPromptSubmit`, `Stop`, `SessionEnd`).
   - Stale sessions (no event for N hours, configurable) are shown dimmed and pruned.
2. **Pull requests.** GraphQL via `gh api graphql`, per configured owner (org or user),
   paginated: repositories ordered by `pushedAt` (only the N most recently pushed,
   default 30), open PRs per repo (first 20), `latestOpinionatedReviews(first: 100)` (the latest APPROVED/CHANGES_REQUESTED review of every reviewer, with `commit.oid`; if `totalCount` > 100 the approval is *unknown*) and last
   20 comments (with author and association). When a page limit is hit the section says
   so ("showing 20 of 57") instead of silently truncating.
3. **Actions and runners.** For repos pushed in the last N days: `in_progress` and
   `queued` workflow runs (`gh api repos/{r}/actions/runs?status=...`). Self-hosted
   runners per org (`orgs/{o}/actions/runners`), and per repo when configured.
4. **Deploys.** Latest run of a configured workflow name (e.g. "Deploy") per repo on the
   default branch and on the base branch of each open PR: running / failed / cancelled /
   green / none / unknown.
5. **Request budget.** Hard cap per refresh cycle (default 60 REST calls, configurable).
   Per active repo (pushed in the last N days, default 3, max 30): **one** call to
   `actions/runs?per_page=30`, filtered locally for `queued`/`in_progress` and for the
   latest run of the deploy workflow on the default branch. If the deploy run is not in
   that page, kiu makes the filtered call
   `actions/workflows/{file}/runs?branch=<default>&per_page=1` (counted in the budget);
   if the budget is exhausted the deploy is *unknown*. If the page is full and its oldest
   run is still queued or in progress, the Actions section shows "may be incomplete" for
   that repo. One extra
   `actions/workflows/{file}/runs?branch=X&per_page=1` only for distinct non-default base
   branches of open PRs. Runners: one call per owner with `per_page=100` (more pages are
   shown as "showing 100 of N"). Calls are ordered by priority (runs of repos with open
   PRs first); when the cap is reached the remaining repos are shown as "not refreshed"
   and their data counts as *unknown*; on HTTP 403/429 or `X-RateLimit-Remaining` below 10% kiu backs off
   (doubling the interval up to 15 min) and shows the reset time. The remaining quota is
   displayed in the header.
6. **Permissions.** Reading runners needs admin access on the org or repo (classic token
   `admin:org` / `repo`, or fine-grained "Self-hosted runners: read"). On 403/404 the
   runners section shows "no access" for that owner, never "0 runners". Same rule for
   every section: an error is shown as an error with the age of the last good data.

## Approval model

- Default: GitHub reviews. The latest review of each reviewer counts; the PR is
  *approved for head* only if at least one reviewer's latest review is `APPROVED` with
  `commit.oid == headRefOid` and **no** reviewer's latest review is `CHANGES_REQUESTED`,
  whatever the order between reviewers. An approval on an older commit is shown as
  *approval stale*.
- Optional rule in config: a comment counts as approval only if (a) its author is in a
  configured allow-list of logins, or has association OWNER/MEMBER/COLLABORATOR when
  the list is empty, (b) its body contains the SHA pattern with the current head SHA,
  and (c) it is the latest matching comment from that author for that SHA (a later
  "rejected" pattern revokes it). Example, off by default: `commit: <sha>` plus
  `APPROVED: yes` / `APPROVED: no`.
- A PR is **ready** only when all are known and true: checks green, approval satisfied
  for the head SHA, `mergeable == MERGEABLE`, and the last deploy of the base branch is
  green or no deploy workflow is configured for that repo. Running, failed, cancelled or
  unknown data never yields *ready*. If the **latest** refresh of any input of a PR failed
  or was skipped by the budget, the PR is not *ready*, even if older data is still shown
  (marked with its age).

## Screen

```
kiu — 3 waiting on you · 2 running · refreshed 12s ago               q quit  r refresh
AGENTS        needs permission  api-server   "Allow Bash: npm test?"          4m
              waiting input     web-app      turn finished                    22m
PULL REQUESTS org/repo#104  ready     checks ✓  approved head  mergeable        1h
              org/repo#105  blocked   checks …  approval stale (old SHA)        3h
ACTIONS       org/repo  CI  running 52m  runner-2      org/repo  Deploy queued 8m
RUNNERS       runner-1 idle · runner-2 busy · runner-3 busy · runner-4 offline
DEPLOYS       org/repo main ✓ 2h ago   org/other main ✗ failed 1d ago
```

- Sections ordered by urgency: things waiting on the human first.
- All text from hooks and GitHub is sanitised before display (`--once` included):
  control characters and escape sequences are stripped; `--json` emits escaped strings.
- Refresh every 60 s (configurable, minimum 30 s); agents section re-read every 2 s
  from local files. `--once` prints a single plain-text snapshot and exits (scripts,
  status bars). `--json` for the same snapshot as JSON.

## Config

`$XDG_CONFIG_HOME/kiu/config.toml`: owners, repo include/exclude, deploy workflow name,
approval comment rule, stale threshold, refresh interval. Sensible defaults: the
user's own login and orgs from `gh api user/orgs`.

## Phases

### Phase 1 — skeleton and GitHub queue
- [ ] Go module, `kiu` command, config loading with defaults, `gh` presence and auth check
- [ ] `gh api` runner wrapper with timeout and clear error when `gh` is missing or logged out
- [ ] PR query with pagination and truncation notice; approval evaluation per head SHA
      (reviews + optional comment rule with trusted authors and revocation); ready rule
      with tests for stale, unknown, failed and cancelled cases
- [ ] Actions runs, runners (with "no access" state), deploys; request budget and
      back-off with tests on recorded 403/429 responses
- [ ] `--once` and `--json` output
- [ ] Unit tests with recorded JSON fixtures (no network in tests)
- [ ] CI: `go vet`, tests, and a check that fails if **any** package (wrapper included)
      imports `net`, `net/http`, `net/rpc`, `crypto/tls` or similar
- [ ] The `gh` wrapper accepts only a fixed allow-list of read operations: `gh api` with
      method GET (or `graphql` with a query, never a mutation), endpoints built from
      constants plus validated owner/repo names; no local file content or hook payload is
      ever passed as an argument. Tested.

### Phase 2 — agent sessions
- [ ] `kiu hook claude` (stdin) and `kiu hook codex` (argv) writing state files atomically
- [ ] Verify Codex payload against openai/codex source; document both setups in README
- [ ] Stale handling and pruning; never store prompt or assistant text
- [ ] Tests with sample payloads, symlink and permission attacks on the state directory

### Phase 3 — live screen
- [ ] Full-screen ANSI renderer with sections, colours, keys `q` `r`, terminal resize
- [ ] Graceful degradation on narrow terminals and when GitHub calls fail (show last data
      with age, never crash)

### Phase 4 — release
- [ ] README (install, hooks setup, privacy statement), CHANGELOG
- [ ] Release binaries for macOS and Linux (amd64/arm64) via GitHub Actions with checksums
- [ ] Homebrew tap is out of scope for v0.1

## Out of scope for v0.1
Actions that change anything on GitHub, desktop notifications, GitLab/Bitbucket,
Windows support, web UI.

## Review log
- Codex, 3 rounds (14/12/2026): round 1 nine findings, round 2 four, round 3 one
  (run page truncation), accepted and fixed after the third round (mediated).
