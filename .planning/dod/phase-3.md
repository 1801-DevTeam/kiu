# Definition of Done — Phase 3: live screen

Derived from `.planning/PLAN.md` (Screen, Phase 3), plus requests that came from running
`kiu --once` on real data. The visual reference is btop: full-screen boxes with borders
and titles. **Readability is the key requirement.** The plan stays the reference; this
file lists how phase 3 is checked.

## Library

The plain ANSI renderer is not enough for boxes, scrolling, filtering and
flicker-free redraws, so phase 3 adds Bubble Tea and Lip Gloss (charmbracelet, MIT).
None of their packages opens a connection: the network check still forbids `net`,
`net/http`, `crypto/tls`, `golang.org/x/net` and the rest. `net/netip`, a value type for
IP addresses with no I/O that the libraries reach only through `net/url` parsing, is
removed from the forbidden list, with the reason written in the script. Versions are
explicit in `go.mod` (direct requirements, no `latest`) and their checksums are in
`go.sum`; CI builds with `-mod=readonly`.

## Criteria

1. **Start.** `kiu` with no flags opens the live screen. When stdin or stdout is not a
   terminal, it exits 2 suggesting `--once` or `--json`.
2. **Terminal.** Alternate screen, raw keys, hidden cursor. The terminal is restored on
   `q`, Ctrl-C, SIGINT, SIGTERM, SIGHUP and on a panic (Bubble Tea restores it; a panic
   in the background refresh is recovered and shown as a refresh error). Resize redraws
   at the new size. Redraws do not flicker (Bubble Tea's renderer only rewrites changed
   lines).
3. **Layout.**
   - A fixed header: totals (agents waiting, ready to merge, blocked, running), GitHub
     quota, and the refresh state (`refreshed 12s ago`, or progress while reading).
   - Top: what needs an action — **Agents** waiting and **Ready to merge** — in
     boxes that stand out. Then **Pull requests** (the others, toned down), Dependabot
     last as one line per repository. Then **Actions**, **Runners** and **Deploys** side
     by side.
   - Boxes have rounded borders and the title in the top border, with a count.
   - On terminals narrower than 100 columns boxes stack instead of sitting side by
     side. Below 40 columns or 10 rows only "terminal too small" is shown.
   - A help line at the bottom lists the keys.
4. **Keys.** `q` / Ctrl-C quit; `r` refresh now; `tab` / `shift+tab` move the focus
   between boxes (the focused border is highlighted); `↑ ↓ j k`, `PgUp PgDn`, `g G`
   scroll the focused box; `/` starts a filter (case-insensitive, on every box), `enter`
   keeps it, `esc` clears it; `?` shows or hides the full help.
5. **Readable rows.** Every row reads at a glance, in aligned columns:
   - **status word and colour** (never colour alone): `ready` green; `blocked` amber;
     `failing` red (conflicts, CI failed, changes requested, deploy failed); `running`
     blue; `draft` and stale items dimmed;
   - `repo#number`, then the title cut with `…` (never wrapped), then **one** reason
     for a blocked PR, the most important, then the age. Every not-ready cause of the
     phase 1 ready rule has a plain-words reason; the first that applies wins:

     | # | cause (ready rule)          | reason shown         | status    |
     |---|-----------------------------|----------------------|-----------|
     | 1 | mergeable CONFLICTING       | `conflicts`          | `failing` |
     | 2 | checks failed               | `CI failed`          | `failing` |
     | 3 | approval changes_requested  | `changes requested`  | `failing` |
     | 4 | base deploy failed          | `deploy failed`      | `failing` |
     | 5 | draft                       | `draft`              | `draft`   |
     | 6 | approval none               | `needs approval`     | `blocked` |
     | 7 | approval stale              | `approval outdated`  | `blocked` |
     | 8 | checks pending              | `CI running`         | `blocked` |
     | 9 | base deploy running         | `deploy running`     | `blocked` |
     | 10| base deploy cancelled       | `deploy cancelled`   | `blocked` |
     | 11| checks none                 | `no CI`              | `blocked` |
     | 12| base deploy none            | `never deployed`     | `blocked` |
     | 13| mergeable UNKNOWN or other  | `merge state unknown`| `blocked` |
     | 14| checks unknown              | `CI unknown`         | `blocked` |
     | 15| approval unknown            | `approval unknown`   | `blocked` |
     | 16| base deploy unknown         | `deploy unknown`     | `blocked` |
     | 17| data not refreshed          | `data not refreshed` | `blocked` |

     A cause not in the table (a future change to the rule) is shown sanitised as it
     is, so nothing is hidden. Stale data (17) is listed last because the older
     causes, when present, are still the more useful explanation; the age column and
     the box's status line show that the data is old.
   - Nothing is repeated on a row; no internal terms in the columns (no `mergeable`,
     `rollup`, `not_configured`).
   - Agents: status word (`needs permission`, `waiting`, `finished`, `working`),
     project, tool if any, age.
   - Colours come from a palette with readable contrast on both dark and light
     backgrounds (Lip Gloss adaptive colours); `NO_COLOR` turns colours off and the
     status words still carry the meaning.
6. **Same content as `--once`.** The screen and `--once` build their rows from one
   function: `--once` prints the same sections, in the same order, with the same aligned
   columns and the same single reason. Text from GitHub and hooks is sanitised.
   `--json` is unchanged.
7. **Empty states.** No agent sessions: a one-line hint to set up hooks. No deploys
   shown: a hint to set `deploy_workflow` (a file name such as `deploy.yml`).
8. **Refresh, progress and speed.**
   - GitHub is refreshed every `refresh_seconds` (default 60, minimum 30) and on `r`,
     in the background, at most one at a time; keys keep working meanwhile.
   - Agents are re-read every 2 s; ages are redrawn.
   - The screen fills as data arrives: agents at once, pull requests as soon as they
     are read (marked `checking` until their Actions and deploy data arrive), the rest
     at the end. The header shows the progress.
   - `--once` and `--json` print a progress line on stderr when stderr is a terminal
     (`reading acme… 12/30 repositories`), cleared at the end; nothing when redirected.
   - Owners and repositories are read in parallel, at most 4 `gh` processes at once in
     total (a semaphore in the `gh` client shared by every call); the request budget
     and back-off stay exact (under a lock); repositories start in priority order.
   - When `gh` is missing or logged out the screen opens with the agents and the error;
     the check is retried at the next refresh. A failed refresh keeps the previous data
     with its age.
9. **Tests** (no terminal, no network):
   - row building: one reason per PR for every row of the table and its priority
     (pairs of causes), the fallback for an unknown cause, status words, no
     repetition, Dependabot grouping, ready-to-merge section, empty-state hints;
   - the Bubble Tea model driven by messages: keys (quit, refresh, focus, scroll,
     filter, help), resize, a refresh that is slow (keys still handled, a second `r`
     does not start another), a refresh that fails or panics (previous data kept, error
     shown), a partial snapshot shown while reading;
   - view: boxes fit the given width and height exactly, titles truncated with `…`,
     narrow layout stacks, too-small screen, `NO_COLOR` keeps the status words;
   - parallel refresh: budget never exceeded, at most 4 `gh` calls at once (a fake
     executor counts calls in flight), progress callbacks in order;
   - non-terminal start exits 2;
   - `go test -race`, `go vet`, gofmt and the network check pass in CI.
10. **Manual check in a real terminal** before the pull request, listed in the PR:
    open, resize, scroll, filter, `r`, `q`, Ctrl-C, `kill -TERM`, the terminal is usable
    after each exit; a dark and a light theme; `--once` progress on real data.
    Screenshots are sent for review before the pull request.
11. **Docs.** README describes the live screen, its keys and the colours.

## Added after review with the user

12. **Views.** `kiu [all|prs|agents|ci]` (before or after the flags) shows only part of
    the screen: `prs` ready to merge and pull requests, `agents` agent sessions, `ci`
    Actions, runners and release/deploy. It applies to the live screen and `--once`;
    `--json` is unchanged. Keys `1`–`4` switch view in the live screen; `tab` visits
    only the boxes on screen. An unknown view exits 2 naming the valid ones.
13. **More colour, same contrast.** Each box has its own accent (border and title):
    agents purple, ready to merge green, pull requests blue, Actions orange, runners
    teal, release/deploy pink; the focused box has a solid title and a stronger
    border. In a row the status word is bold in its colour, the reference bold, the
    reason coloured, the age and low-priority rows dimmed. Adaptive light/dark colours.
14. **Release / deploy.** The deploys section is renamed "Release / deploy" and shows
    the last deploy-workflow run on each repository's default branch. With nothing to
    show (no `deploy_workflow`, or no repository has it) it is hidden; the `?` help and
    the README explain what it is and how to turn it on. This replaces the empty-state
    hint of criterion 7.
15. **Runners only when useful.** Only self-hosted runners can be listed, with admin
    access. The runners box (and `--once` section) appears only when at least one
    self-hosted runner was read; "no access" and "no runners" are not shown.
    `runners = false` in the config skips the runner calls entirely. Actions keeps
    showing queued jobs, since waiting for a runner concerns everyone.
16. **Small screens.** When not every box of the view fits at its minimum height, the
    focused box is shown alone at full height (`tab` changes it), so no box becomes
    unreachable. The header drops, in order, the quota, the long labels and the refresh
    state before cutting anything. `--once` keeps lines within the terminal width,
    moving the quota to its own line when needed.

## Not in this phase

Mouse, opening pull requests in the browser, actions on GitHub (kiu stays read-only),
themes, release and packaging (phase 4).

Verified: yes (Codex review, round 3, 2026-12-15)
