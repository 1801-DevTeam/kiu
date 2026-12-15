# kiucli

`kiu` is a terminal screen, in the spirit of btop, that shows everything currently
waiting on you: AI agent sessions waiting for a human, pull requests and their approval
state, GitHub Actions runs, self-hosted runners and the latest deploys.

**Status:** v0.1.1. macOS and Linux.

## Privacy

`kiu` runs entirely on your machine.

- **No network code of its own.** It opens no connection, sends no telemetry and never
  checks for updates. CI fails if any package, dependencies included, imports a
  networking library (`net`, `net/http`, `crypto/tls`, ...); only the pure parsers
  `net/url` and `net/netip` are allowed.
- **GitHub is read through your [GitHub CLI](https://cli.github.com)**, with your
  existing `gh` login: read-only `gh api` calls for pull requests, reviews, checks,
  Actions runs and runners. `kiu` never writes to GitHub and never reads your token.
- **What it keeps on disk**, all in your home directory: the optional config file
  (`~/.config/kiu/config.toml`) and the agent session states written by the hooks
  (`~/.local/state/kiu/agents/`, see [Agent sessions](#agent-sessions)). Prompts,
  messages, tool input and transcripts are never stored. GitHub data is kept in memory
  only.
- **Removing everything**: delete the binary, `~/.config/kiu` and `~/.local/state/kiu`
  (or the `$XDG_CONFIG_HOME` / `$XDG_STATE_HOME` equivalents), and remove the hook
  entries from your Claude Code and Codex settings.

## Install

Only github.com is supported, not GitHub Enterprise Server.

Requirements: the [GitHub CLI](https://cli.github.com), logged in (`gh auth login`).
Listing self-hosted runners needs admin access to the organisation or repository;
everything else needs only read access.

Download the archive for your system from the
[latest release](https://github.com/1801-DevTeam/kiucli/releases/latest), check it
against `checksums.txt` and put `kiu` in a directory on your `PATH`. Each step runs only
if the previous one succeeded, so nothing is installed when the checksum does not match:

```sh
v=v0.1.1
os=darwin    # or linux
arch=arm64   # or amd64
a="kiu_${v}_${os}_${arch}"
gh release download "$v" -R 1801-DevTeam/kiucli -p "$a.tar.gz" -p checksums.txt &&
  grep " $a.tar.gz\$" checksums.txt | shasum -a 256 -c &&   # sha256sum -c on Linux
  tar -xzf "$a.tar.gz" &&
  mkdir -p ~/.local/bin &&
  install -m 0755 "$a/kiu" ~/.local/bin/kiu &&
  ~/.local/bin/kiu --version
```

If `~/.local/bin` is not on your `PATH`, add `export PATH="$HOME/.local/bin:$PATH"` to
your shell profile, or install into another directory that is.

The macOS binaries are not signed. If macOS blocks the downloaded file, remove the
quarantine flag after checking the checksum: `xattr -d com.apple.quarantine ~/.local/bin/kiu`.

Or build from source (Go 1.25 or later): `go install github.com/1801-DevTeam/kiucli/cmd/kiu@latest`.

## First run

```sh
kiu              # live screen
kiu prs          # only pull requests (views: all, prs, agents, ci)
kiu --once       # plain-text snapshot (progress on stderr when it is a terminal)
kiu agents --once
kiu --json       # the whole snapshot as JSON
kiu hook install --print   # the hook settings for Claude Code and Codex
```

## The live screen

What needs you comes first: **Agents** waiting for you and pull requests
**Ready to merge**. Then the other **Pull requests**, each with one reason it is
blocked (`conflicts`, `CI failed`, `needs approval`, ...), and Dependabot updates folded
into one line per repository. At the bottom, **Actions** (running and queued jobs),
**Runners** and **Release / deploy** side by side (stacked on terminals narrower than
100 columns).

- **Runners** lists self-hosted runners only: GitHub-hosted ones cannot be listed, and
  reading self-hosted ones needs admin access. The box is hidden when there are none
  or access is denied; `runners = false` in the config skips them entirely.
- **Release / deploy** shows, per repository, the last run of your deploy workflow on
  the default branch. It appears once `deploy_workflow` is set (a workflow file name
  such as `deploy.yml`); the same state is part of the ready-to-merge rule.

Views keep only part of the screen: `all` (default), `prs`, `agents`, `ci`. Pass one
as an argument (`kiu prs`, also with `--once`) or press `1`–`4` in the live screen.

Every row starts with a status word, so colour is never the only signal: `ready`
(green), `blocked` (amber), `failing` (red), `running` (blue), dimmed for low-priority
or stale items. Colours read on dark and light backgrounds; `NO_COLOR=1` turns them off.

GitHub is read every `refresh_seconds` in the background (at most 4 `gh` processes at
once); the screen fills in as the data arrives. Agents are re-read every 2 seconds.

| Key | Action |
|-----|--------|
| `1` `2` `3` `4` | view: all, pull requests, agents, CI |
| `q`, `ctrl+c` | quit |
| `r` | refresh now |
| `tab`, `shift+tab` | next / previous box |
| `↑ ↓`, `j k`, `PgUp PgDn`, `g G` | scroll the focused box |
| `/` | filter every box (`enter` keeps it, `esc` clears it) |
| `?` | full help |

Optional configuration: `$XDG_CONFIG_HOME/kiu/config.toml` (default
`~/.config/kiu/config.toml`):

```toml
owners = ["my-user", "my-org"]   # default: your gh login and its organisations
include = ["my-org/*"]           # owner/repo globs; empty means all
exclude = ["my-org/archive-*"]
deploy_workflow = "deploy.yml"   # workflow file whose last run is the deploy state
runner_repos = []                # repositories whose own runners to list
refresh_seconds = 60             # minimum 30
request_budget = 60              # REST calls per refresh, minimum 3
active_days = 3                  # repositories pushed within this window get Actions data
repo_limit = 30                  # most recently pushed repositories per owner
stale_hours = 12                 # agent sessions idle this long are marked stale

# Optional: let a comment count as approval for the current head commit.
[approval_comment]
enabled = false
authors = []                     # empty: OWNER, MEMBER or COLLABORATOR
sha_pattern = "commit: {sha}"
approve = "APPROVED: yes"
reject = "APPROVED: no"
```

## Agent sessions

`kiu hook` records, in a private local directory, which AI agent sessions are waiting
on you. Add it as a hook; it always exits 0, prints nothing and never answers a
permission request, so it cannot change what the agent does.

`kiu hook install --print` prints the settings below with the full path of your `kiu`
binary, ready to paste. It does not change any file.

The Agents box is always on screen, first, in every view. Each line reads as a sentence,
with how long the agent has been waiting:

```
Claude · kiucli  — waiting for your approval: Bash   4m
Claude · flows   — finished, your turn               1h
```

Permission requests come first, in the strongest colour. The name is the project folder
and the agent; several sessions in one folder get a short id suffix.

**Claude Code** — in `~/.claude/settings.json`:

```json
{
  "hooks": {
    "Notification":       [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PermissionRequest":  [{ "matcher": "*", "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PostToolUse":        [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PostToolUseFailure": [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "UserPromptSubmit":   [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "Stop":               [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "SessionEnd":         [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }]
  }
}
```

**Codex** — in `~/.codex/config.toml`, for finished turns:

```toml
notify = ["kiu", "hook", "codex"]
```

and in `~/.codex/hooks.json` (same format as Claude Code's `hooks` object), for
permission requests and session state: `PermissionRequest`, `PostToolUse`,
`UserPromptSubmit`, `Stop` and `SessionEnd`, each running `kiu hook codex`. Codex runs
new hooks only after you approve them with `/hooks`.

Known limit: agents do not say which call a permission request belongs to. If two calls of
the same tool run in parallel, the end of one clears the wait of the other.

**What is stored**, per session, in `$XDG_STATE_HOME/kiu/agents/` (default
`~/.local/state/kiu/agents/`, mode 0700, files 0600): the agent, a hash of the session
id, the working directory, the state (needs permission, working, turn finished), the
tool name of a permission request, and the time. Prompts, messages, tool input and transcripts are never stored; the line kiu shows is built from the state
and the tool name. Sessions idle for longer than `stale_hours` are marked stale; after
twice that they are deleted.

## Uninstall

Delete the `kiu` binary, the hook entries in `~/.claude/settings.json`,
`~/.codex/config.toml` and `~/.codex/hooks.json`, and the folders `~/.config/kiu` and
`~/.local/state/kiu`.

## Releasing

Maintainers: add a `## vX.Y.Z` section to [CHANGELOG.md](CHANGELOG.md), merge, then push
the tag `vX.Y.Z` on `main`. The release workflow runs the CI checks, builds the archives
with `scripts/release-build.sh` and publishes them with `checksums.txt`.

## Licence

MIT
