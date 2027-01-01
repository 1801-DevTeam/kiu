# Changelog

## Unreleased

- **Order**: the five views are now `1` all, `2` agents, `3` ci, `4` prs, `5` worktrees, so the
  keys `2`, `3` and `4` change (`kiu prs`, `kiu agents` and the other commands are as before). In
  every box what is broken or waits for you comes first, then what works, and what is fine last;
  among equals the oldest first for what waits, the most recent for the rest. Agents: waiting for
  you (the longest first), disconnected or silent (the latest first), at work (by name, so rows do
  not jump), finished. Ready to merge: by last update, the oldest first. Pull requests: failing,
  conflicts, blocked, draft, Dependabot. Actions: running, then queued. Runners: offline, busy,
  idle. Release / deploy: failed first, deployed last. Worktrees: unpublished first, then local
  files and unknown, then in use, then the rest, the biggest among equals; repositories the same
  way, unpublished work (even in a copy in use) first. The same order applies to `--once`;
  `--json` is unchanged.
- The cursor follows its row when rows move, as soon as you have pressed a key in the box.
- The Agents box is now only in the `all` and `agents` views; the header still counts the
  agents that wait. Ready to merge takes the whole width in `prs`.

## v0.10.0

- **Leftovers**: test runs often leave things running and the computer slows down. kiu now
  counts them in the header, `leftovers 3 · 5.5 cpu · 1.2 GB` (yellow; red when together they
  use more than one processor or there are more than ten), and `kiu leftovers` (also
  `--json`) lists them: kind, process, how long, processor, memory, who started it and the
  folder. It counts three things, all running for more than 30 minutes: hidden browsers
  (started headless, with a profile in a temporary folder) with everything they started;
  tmux servers on a socket of their own (not the default one) that nobody is attached to,
  whose parent is gone, and that are either named as a test (the word test or tests, also
  with a number after it) or have every pane working in a temporary folder; and programs
  whose parent is gone, working in a temporary folder, that use at least 1% of a CPU or
  200 MB of memory. Your everyday browser is never
  counted. kiu only reports, it closes nothing, and never shows the arguments of a command.
  To clean up, ask your agent: "run `kiu leftovers` and clean up what is safe to close".

## v0.9.0

- **Worktrees**: a new view, key `5` or `kiu worktrees` (also with `--once` and `--json`),
  lists the git worktrees and the repositories cloned more than once on this computer, the
  biggest first, with their disk space and what would be lost with each one: changes,
  commits on no remote, a stash, ignored `.env` files and local databases. A folder where an
  agent works says `in use`. kiu only reports: it deletes nothing. Measuring runs in the
  background when the view opens; `worktree_roots` sets where to search (default: your home
  folder). See [the screen](docs/screen.md#worktrees).

## v0.8.0

- **Questions and background work**: an agent that asks you a question now reads `waiting for
  your answer`, in the same strong colour as a permission request, and it counts as waiting
  and gets a notification. A turn that ended while tasks it started still run reads `working
  in background` instead of `finished, your turn`. Run `kiu hook install` again to add the new
  hook (Claude Code's PreToolUse, only for its question tool).
- **No CI**: a pull request with no checks at all can never be ready. It now says `no CI`
  instead of `needs approval` or other waiting reasons; conflicts, failed CI and drafts still
  come first. Dependabot lines say it too, in amber.
- **Real totals**: Dependabot lines read "N Dependabot PRs", and the Pull requests title
  gives the real count when lines group several: "21 PRs in 10 rows".

## v0.7.2

- **Built with Go 1.27**: Go 1.25 no longer gets security fixes. On a Mac, kiu now
  needs macOS 13 or later. To build it from source you need Go 1.27.5 or later.

## v0.7.0

- **Start screen**: the logo and your main settings while the first data arrives, until you
  press a key. `o` opens the options. `start_screen = false` turns it off. In the options,
  Refresh is now Screen.

## v0.6.1

- **Clearer options**: each group says what it is for, and every explanation is rewritten and
  has more room. "Approval" is now **Ready rules**: it only decides which pull requests kiu
  lists as ready, and changes nothing on GitHub.

## v0.6.0

- **AI limits**: a line under the totals shows how much of your Claude and Codex
  subscriptions is used, amber from 80% and red from 95%. Codex needs nothing; for Claude Code
  run `kiu hook install` again, which adds the `kiu statusline` status line if you have none.
  `ai_limits = false` hides it.
- **Deploys per repository**: `deploy_repos` lists the repositories that deploy with another
  workflow file or from another branch or tag. In the options: the new Deploys group.
- **Deploy lines say what went out**: the commit or pull request title, and the branch or
  version when it is not the default branch. `released` for programs, `deploying` while it
  runs, and a reason for `never` and `missing`.

## v0.5.2

- **Licences**: each release archive now has a `NOTICE` file with the licences of the
  software compiled into kiu, and the README explains what the MIT licence allows.

## v0.5.1

- **The repository is now `1801-DevTeam/kiu`**, like the command. Nothing else changes: the
  old addresses and an existing Homebrew installation keep working. New installations use
  `brew tap 1801-devteam/kiu https://github.com/1801-DevTeam/kiu` and
  `brew install 1801-devteam/kiu/kiu`; from source, the module is
  `github.com/1801-DevTeam/kiu`.

## v0.5.0

- **Options screen**: press `o` to change every setting without leaving kiu. Each one is
  explained and checked as you change it; `s` saves to `config.toml`, keeping your comments,
  and applies the new settings at once. Without a config file, kiu points to it at the start.

## v0.4.0

- **Enter opens the selected line**: the GitHub page of a pull request, job or deploy, or
  the terminal of an agent (iTerm2, Terminal, tmux). `↑ ↓` now move a cursor.
- **Notifications**: `notifications = true` in the config shows a desktop notification when
  an agent asks for permission. Off by default.
- **Disconnected sessions**: an agent whose terminal was closed or that crashed is shown as
  disconnected instead of waiting forever. No new hook is needed; it works from the next
  prompt of each session.
- A screenshot and a table of hook compatibility in the README. The tests now run on macOS
  too.

## v0.3.0

- **Working alone**: `require_approval = false` in the config lets a pull request be ready
  without an approval, since GitHub does not let you approve your own. Failed checks,
  conflicts, requested changes and GitHub's own review rules still block it. The default
  is unchanged.

## v0.2.2

- **The screen stays still**: boxes have a fixed share of the height, whatever they hold
  (only an error line, or the Runners and Release / deploy boxes coming and going, can move
  them), and a refresh keeps the last complete data on screen until the new one is ready.
- **Agents are listed by name**, so each one keeps its place. Those waiting for you are
  still counted in the header and shown in red.

## v0.2.1

- **Session names**: a Claude Code session named with `/rename` or `claude --name` shows
  that name first, with the agent and folder at the end. `kiu --json` has it as `title`.
  No new hook is needed; the name appears at your next prompt. kiu now stores this name
  on your machine, and no other free text.
- **Fix:** right after `kiu hook install` the Agents box no longer says the agents are
  not connected.

## v0.2.0

- **Homebrew**: `brew tap 1801-devteam/kiucli https://github.com/1801-DevTeam/kiucli`,
  then `brew install 1801-devteam/kiucli/kiu`.
- **`kiu hook install`** now connects Claude Code and Codex for you: it shows the hooks it
  would add, asks, saves a copy of each file and adds only what is missing.
  `kiu hook install --print` still only prints them.
- The hooks use Homebrew's fixed link to `kiu`, so they keep working after an upgrade.

## v0.1.1

- **Fix:** Claude Code sessions that had simply finished a turn showed as "waiting for
  your answer". Claude sends its `idle_prompt` notification after any turn left alone
  for about a minute, so kiu now ignores it: only a permission request counts as
  waiting. Sessions recorded by v0.1.0 in that state read as "finished, your turn".
- **Fix:** a permission you granted no longer shows as waiting until the turn ends. This
  needs the new `PostToolUse` hooks: run `kiu hook install --print` again and add them.
- **Fix:** a pull request is never "ready" when GitHub itself refuses the merge (required
  reviews, branch rules, branch behind its base).
- **Fix:** with the comment rule on, a pull request with more comments than kiu reads has
  an unknown approval, because an older comment may hold a rejection.
- **Fix:** Actions says when older runs were not checked.
- **Fix:** cleaning up old sessions checks the file again under a lock before deleting it.
  One rare case is left: a hook that cannot get the lock within about 100 ms records its
  event anyway, and a clean-up of that same session at that moment can still remove it;
  the session returns at its next event. Hooks no longer wait for a disk sync.
- The header counts as "waiting" only agents that wait for your approval.

## v0.1.0

First release.

- **Live screen** (`kiu`): agent sessions waiting for you, pull requests ready to merge
  or blocked (one plain reason each, Dependabot folded per repository), GitHub Actions
  runs, self-hosted runners and the last deploy of each default branch. Views `all`,
  `prs`, `agents`, `ci`; scroll, filter and help keys; colours for dark and light
  terminals, or none with `NO_COLOR`.
- **Snapshots**: `kiu --once` (plain text) and `kiu --json`.
- **Agent hooks** for Claude Code and Codex: `kiu hook claude|codex` records only the
  state of each session; `kiu hook install --print` prints the settings to add.
- **Optional approval rule**: a comment such as `commit: <sha>` + `APPROVED: yes` can
  count as approval for the current head commit.
- **Local only**: GitHub is read through your `gh` CLI, read-only; no network code of
  its own (checked in CI), no telemetry.
- Binaries for macOS and Linux, amd64 and arm64, with SHA-256 checksums.
