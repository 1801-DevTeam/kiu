# The live screen

What needs you comes first: **Agents** waiting for you and pull requests
**Ready to merge**. Then the other **Pull requests**, each with one reason it is
blocked (`conflicts`, `CI failed`, `no CI`, `needs approval`, ...), and Dependabot pull
requests folded into one line per repository; the box title then gives the real total ("21
PRs in 10 rows"). `no CI` means the pull request has no checks at all, so it cannot become
ready; the Dependabot line says it too ("no CI", or "2 no CI" for some). At the bottom,
**Actions** (running and queued jobs),
**Runners** and **Release / deploy** side by side (stacked on terminals narrower than
100 columns).

[Actions, runners and deploys](actions.md) explains how to set up and read these three boxes.

## Order

Every box follows one rule: what is broken or waits for you first, then what works, what is
fine last. Among equals, the oldest comes first for what waits and the most recent for the rest, except
where a box below says otherwise.

- **Agents**: waiting for you (the longest first), disconnected or silent (the latest first), at
  work (by name, so rows do not jump at every event), finished (the latest first).
- **Ready to merge**: by last update, the oldest first.
- **Pull requests**: failing, conflicts, blocked, draft, Dependabot updates.
- **Actions**: running (the latest first), then queued (the oldest first). **Runners**: offline, busy, idle. **Release / deploy**:
  failed, cancelled, missing, unknown, deploying, never run, deployed.
- **Worktrees**: see below.

The same order is used by `--once`. The Agents box is in the `all` and `agents` views only; the
header counts the agents that wait in every view.

## Start screen

At the start kiu shows its logo and your main settings while the first data arrives, and
stays there until you press a key: `o` opens the options, `q` quits, any other key goes on.
`start_screen = false` turns it off.

## Views and colours

Under the totals, one line shows how much of your Claude and Codex subscriptions is used
(see [AI limits](agents.md#ai-limits)).

Views keep only part of the screen: `all` (default), `agents`, `ci`, `prs`, `worktrees`.
Pass one as an argument (`kiu prs`, also with `--once`, which prints plain text and its
progress on stderr when that is a terminal) or press `1`–`5` in the live screen.

Every row starts with a status word, so colour is never the only signal: `ready`
(green), `blocked` (amber), `failing` (red), `running` (blue), dimmed for low-priority
or stale items. Colours read on dark and light backgrounds; `NO_COLOR=1` turns them off.

## Worktrees

The `worktrees` view (key `5`, or `kiu worktrees`) shows where copies of your repositories
take disk space: every git worktree, and every clone of a repository cloned more than once
(same remote). It is for finding what agents leave behind; kiu only reports, it never
deletes anything and offers no key to do it.

Copies of one repository stay together under a line with their total. In a group, `unpublished`
copies come first, then `local files` and `unknown`, then `in use`, then `idle` and `clean`, the
biggest first among equals. Repositories go the same way: unpublished work first (also in a
copy that is in use), then local files or unknown, then the rest, the biggest first among equals; the box title gives how many there are and the total space. Each row starts with a
word:

- `in use`: an agent session kiu knows about works in that folder.
- `unpublished`: changes, commits that are on no remote, or a stash. The row says which.
  For a clone every local branch counts, and its stash; a worktree's other branches and the
  stash stay in its repository, so only its own checkout counts.
- `local files`: nothing unpublished, but files git ignores that would be lost with the
  folder, such as `.env` or a local database.
- `idle`: no commit for 7 days or more, and nothing unpublished.
- `clean`: nothing unpublished.
- `unknown`: git could not read it (for example a repository of another user), or it has
  submodules, whose changes are not checked.

It searches your home folder, or the folders in `worktree_roots`, skipping hidden folders,
`node_modules`, `vendor` and system folders; worktrees kept in a hidden folder (such as
`.claude/worktrees`) are found through their repository. Measuring takes a while, so it runs
in the background, a few folders at a time, when the view opens, and again with `r` or after
10 minutes in the view; never at every refresh. git is only read: without optional locks,
with the repository's hooks, filters, fsmonitor and signature checks turned off, and with no
fetching, not even for a partial clone, since a repository found on disk may be anybody's. The paths stay on screen: kiu writes none to
disk.

## Refresh

GitHub is read every `refresh_seconds` in the background (at most 4 `gh` processes at
once). The first time the screen fills in as the data arrives; later refreshes keep the last
complete data until the new one is ready, and the boxes keep their size
unless one appears or disappears (Runners, Release / deploy) or an error is shown. Agents are re-read every 2 seconds.

## Keys

| Key | Action |
|-----|--------|
| `1` `2` `3` `4` `5` | view: all, agents, CI, pull requests, worktrees |
| `q`, `ctrl+c` | quit |
| `r` | refresh now |
| `tab`, `shift+tab` | next / previous box |
| `↑ ↓`, `j k`, `PgUp PgDn`, `g G` | move in the focused box |
| `enter` | open the selected line |
| `/` | filter every box (`enter` keeps it, `esc` clears it) |
| `o` | options |
| `?` | full help |

`enter` on a pull request, a job or a deploy opens its GitHub page in the browser. On an
agent it brings its terminal to the front: an iTerm2 or Terminal tab on macOS (the first
time, macOS asks whether kiu may control the terminal), or a pane of the same tmux. With
other terminals kiu tells you where the session runs. On a worktree it shows the folder in
the Finder (macOS) or the file manager (Linux).

[Back to the README](../README.md)
