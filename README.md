# kiu

`kiu` is a terminal screen, in the spirit of btop, that shows everything currently
waiting on you: AI agent sessions waiting for a human, pull requests and their approval
state, GitHub Actions runs, self-hosted runners and the latest deploys.

![kiu: agents, pull requests ready to merge or blocked, Actions, runners and deploys on one screen](docs/kiu.png)

**Status:** v0.7.0. macOS and Linux, github.com only (not GitHub Enterprise Server).

## Privacy

`kiu` runs entirely on your machine.

- **No network code of its own.** It opens no connection, sends no telemetry and never
  checks for updates. CI fails if any package, dependencies included, imports a
  networking library (`net`, `net/http`, `crypto/tls`, ...); only the pure parsers
  `net/url` and `net/netip` are allowed.
- **GitHub is read through your [GitHub CLI](https://cli.github.com)**, with your
  existing `gh` login: read-only `gh api` calls for pull requests, reviews, checks,
  Actions runs and runners. Pages open in your browser only when you press `enter`. `kiu` never writes to GitHub and never reads your token.
- **What it keeps on disk**, all in your home directory: the optional config file
  (`~/.config/kiu/config.toml`), the agent session states written by the hooks
  (`~/.local/state/kiu/agents/`, see [Agent sessions](#agent-sessions)) and the last limits
  of Claude (`~/.local/state/kiu/limits/`, see [AI limits](#ai-limits)). The only free
  text in them is the name you gave a session. Prompts, messages, tool input and
  transcripts are never stored. GitHub data is kept in memory only.
- **Removing everything**: delete the binary, `~/.config/kiu` and `~/.local/state/kiu`
  (or the `$XDG_CONFIG_HOME` / `$XDG_STATE_HOME` equivalents), and remove the hook
  entries from your Claude Code and Codex settings.

## Install

With [Homebrew](https://brew.sh):

```sh
brew tap 1801-devteam/kiu https://github.com/1801-DevTeam/kiu
brew install 1801-devteam/kiu/kiu
kiu hook install
```

Use the full name in the second command: Homebrew refuses the short `kiu` from a tap you
have not trusted, and the full name trusts this formula only. It also installs the
[GitHub CLI](https://cli.github.com); if you have never used it, log in once with
`gh auth login`.

The third command connects Claude Code and Codex. It shows what it would add to their
settings and asks before writing; see [Agent sessions](#agent-sessions). Skip it if you
use neither. Then run `kiu`.

Update with `brew update && brew upgrade kiu`. No Homebrew? See
[Manual install](#manual-install).

## First run

```sh
kiu              # live screen
kiu prs          # only pull requests (views: all, prs, agents, ci)
kiu --once       # plain-text snapshot (progress on stderr when it is a terminal)
kiu agents --once
kiu --json       # the whole snapshot as JSON
kiu hook install # connect Claude Code and Codex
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
- **Release / deploy** shows, per repository, the last run of the workflow that deploys:
  what went out, when, and whether it worked. It appears once `deploy_workflow` is set (see
  [Deploys](#deploys)); the same state is part of the ready-to-merge rule.

At the start, while the first data arrives, kiu shows its logo and the details of your
computer: system, model, processor, memory, disk, uptime, shell and terminal. It lasts 2 to 5
seconds and any key skips it. The computer and user names are left out, and nothing is stored
or sent. `start_screen = false` turns it off.

Under the totals, one line shows how much of your Claude and Codex subscriptions is used
(see [AI limits](#ai-limits)).

Views keep only part of the screen: `all` (default), `prs`, `agents`, `ci`. Pass one
as an argument (`kiu prs`, also with `--once`) or press `1`–`4` in the live screen.

Every row starts with a status word, so colour is never the only signal: `ready`
(green), `blocked` (amber), `failing` (red), `running` (blue), dimmed for low-priority
or stale items. Colours read on dark and light backgrounds; `NO_COLOR=1` turns them off.

GitHub is read every `refresh_seconds` in the background (at most 4 `gh` processes at
once). The first time the screen fills in as the data arrives; later refreshes keep the last
complete data until the new one is ready, and the boxes keep their size
unless one appears or disappears (Runners, Release / deploy) or an error is shown. Agents are re-read every 2 seconds.

| Key | Action |
|-----|--------|
| `1` `2` `3` `4` | view: all, pull requests, agents, CI |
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
other terminals kiu tells you where the session runs.

## Options

Press `o` in the live screen to change the settings: what to watch, deploys, when a pull
request counts as ready, agents, refresh. Each group and each setting is explained there, and a value that cannot work is
refused at once. `s` saves and starts the screen again with the new settings; nothing is
written before that.

The settings live in `$XDG_CONFIG_HOME/kiu/config.toml` (default
`~/.config/kiu/config.toml`), which you can also edit by hand. The options screen changes
only the lines you change and keeps your comments. The file is optional:

```toml
owners = ["my-user", "my-org"]   # default: your gh login and its organisations
include = ["my-org/*"]           # owner/repo globs; empty means all
exclude = ["my-org/archive-*"]
deploy_workflow = "deploy.yml"   # workflow file whose last run is the deploy state
deploy_repos = []                # repositories that deploy differently, see Deploys
runner_repos = []                # repositories whose own runners to list
refresh_seconds = 60             # minimum 30
request_budget = 60              # REST calls per refresh, minimum 3
active_days = 3                  # repositories pushed within this window get Actions data
repo_limit = 30                  # most recently pushed repositories per owner
stale_hours = 12                 # agent sessions idle this long are marked stale
notifications = false            # true: desktop notification when an agent asks for permission
start_screen = true              # false: no logo and computer details at the start
ai_limits = true                 # false: no line with the Claude and Codex limits
require_approval = true          # false: a pull request can be ready without an approval

# Optional: let a comment count as approval for the current head commit.
[approval_comment]
enabled = false
authors = []                     # empty: OWNER, MEMBER or COLLABORATOR
sha_pattern = "commit: {sha}"
approve = "APPROVED: yes"
reject = "APPROVED: no"
```

**Ready rules** (`require_approval` and `approval_comment`) only decide which pull requests
kiu lists as ready. They change nothing on GitHub: kiu never approves, merges or unlocks a
pull request.

**Working alone?** GitHub does not let you approve your own pull requests, so with the
defaults yours never become `ready`. `require_approval = false` drops that one condition.
All the others stay: green checks, no conflicts, not a draft, a green deploy if configured,
and nothing GitHub itself refuses. A reviewer asking for changes still blocks.

**Approval by comment** is for reviews that happen outside GitHub's own button, such as a
review by an AI tool or by yourself. When enabled, a comment counts if it comes from one of
`authors` and holds both the `sha_pattern` text, with the full id of the latest commit, and
the `approve` or `reject` text. For each author only the latest such comment counts, and any
`reject` wins over the others' approvals. After a new commit the old comments no longer
count. `kiu` only reads these comments: it never writes them.

### Deploys

`deploy_workflow` is the workflow file that deploys most of your repositories, from their
default branch. `deploy_repos` lists the exceptions, each as `owner/repo: file`, with
`@branch` when it deploys from another branch, or `@*` when it runs on any branch or tag:

```toml
deploy_workflow = "deploy.yml"
deploy_repos = ["my-org/site: publish.yml", "my-org/app: deploy.yml@production", "my-org/tool: release.yml@*"]
```

```
deployed   site  Fix the contact form                                   2h
deploying  app   Faster search (#12)                                    1m  production
released   tool  Faster start                                           3d  v1.2.0
never      new   deploy.yml has never run on main
missing    old   no depoly.yml here: check deploy_repos in the options
```

Workflows with `release` in their file name read `released`: they publish a program rather
than a site. A repository listed in `deploy_repos` is shown even when nothing was pushed in
the last `active_days`. When it deploys from one other branch, that deploy does not hold the
pull requests into the rest.

## AI limits

The second line of the screen shows how much of each subscription is used, for every limit
the agent reports:

```
AI  Claude 5h 22% week 30% · Codex 5h 7% week 81% until Fri 18:20
```

It turns amber from 80% and red from 95%, with the time the limit starts again. These are the
numbers the agents last wrote on this machine: use from elsewhere shows at their next answer,
and numbers older than an hour say so. `ai_limits = false` hides the line.

- **Codex** needs nothing: kiu reads the numbers, and only those, from the end of its latest
  session files in `~/.codex/sessions` (or `$CODEX_HOME`). Directories named after it, such as
  `~/.codex-work`, are shown as other accounts. That file format is not documented: if it
  changes, Codex disappears from the line and the rest keeps working.
- **Claude Code** gives its limits only to a status line, and only with a Claude subscription.
  `kiu hook install` adds one, `kiu statusline`, which prints the model and the limits under
  the prompt and records the percentages. If you already have your own, it stays: pass the same
  input to kiu from your script, for example

  ```sh
  input=$(cat)
  printf '%s' "$input" | kiu statusline > /dev/null
  ```

  Accounts kept apart with `CLAUDE_CONFIG_DIR` (such as `~/.claude-work`) are shown separately.

## Agent sessions

`kiu hook` records, in a private local directory, which AI agent sessions are waiting
on you. It runs as a hook; it always exits 0, prints nothing and never answers a
permission request, so it cannot change what the agent does.

`kiu hook install` adds it for you:

- it shows every hook it would add and writes only after you answer `y`;
- it only adds what is missing: your other settings and hooks stay as they are, and a kiu
  hook you already have counts, wherever its binary is. Running it again adds nothing;
- it saves a copy next to each file it changes (`settings.json.kiu-backup-<date>`);
- if a file is not valid JSON it stops and writes nothing;
- it edits `~/.claude/settings.json` and `~/.codex/hooks.json` (or the files in
  `$CLAUDE_CONFIG_DIR` and `$CODEX_HOME`), and never Codex's `config.toml`. If your Codex
  hooks live in `config.toml`, it tells you and leaves them to you.

Restart open agent sessions afterwards. Codex runs new hooks only after you approve them:
type `/hooks` in Codex.

`kiu hook install --print` only prints the settings, to add them by hand.

The Agents box is always on screen, first, in every view. Each line reads as a sentence,
with how long the agent has been waiting:

```
Billing rewrite  — waiting for your approval: Bash  4m  Claude · billing
Claude · flows   — finished, your turn              1h
```

Agents are listed by name, so each one keeps its place; permission requests have the
strongest colour. A Claude Code session you named
with `/rename` or `claude --name` shows that name first, and the agent and folder at the
end; kiu learns a new name at your next prompt. Other sessions, and Codex ones, show the
agent and the project folder. Sessions whose names look the same get a short id suffix.

By hand, for **Claude Code**: merge this into `~/.claude/settings.json`, do not replace the
file. If an event is already there, add the entry to its list and keep the others:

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
  },
  "statusLine": { "type": "command", "command": "kiu statusline" }
}
```

For **Codex**, in `~/.codex/hooks.json` with the same format: `PermissionRequest`,
`PostToolUse`, `UserPromptSubmit`, `Stop` and `SessionEnd`, each running
`kiu hook codex`. Codex versions without hooks can only report finished turns, with
`notify = ["kiu", "hook", "codex"]` in `~/.codex/config.toml`.

Known limits: agents send no event when you approve a request, so the line keeps saying
`waiting for your approval` until that tool ends, which for a long command can take a while.
They also do not say which call a request belongs to: if two calls of the same tool run in
parallel, the end of one clears the wait of the other.

**What is stored**, per session, in `$XDG_STATE_HOME/kiu/agents/` (default
`~/.local/state/kiu/agents/`, mode 0700, files 0600): the agent, a hash of the session
id, the name you gave the session, the working directory, the process number, the state (needs permission,
working, turn finished), the tool name of a permission request, and the time. The name is
the only free text: it is cut to 100 characters and stripped of control characters.
Prompts, messages, tool input and transcripts are never stored. Sessions idle for longer than `stale_hours` are marked stale; after
twice that they are deleted.

**Notifications.** With `notifications = true` the live screen shows a desktop notification
when an agent starts waiting for your permission: the session name and the tool, nothing
else. kiu must be running, in any tab. It uses `osascript` on macOS and `notify-send` on
Linux; on macOS they appear under "Script Editor", which must be allowed to notify.

**Disconnected sessions.** At each prompt the hook also stores the process number of the
agent. When that process no longer runs and the agent never said goodbye (terminal closed,
crash), the line reads `— disconnected`, no longer counts as waiting, and goes away an hour
after its last event. Agents running in a container or on another machine are not supported.

### Hook compatibility

| Event | What kiu does with it | Claude Code | Codex |
|-------|-----------------------|-------------|-------|
| `UserPromptSubmit` | working; session name and process | 1.0.54 or later | yes, without the name |
| `PermissionRequest` | waiting, with the tool | 2.0.45 or later | yes |
| `Notification` (`permission_prompt`) | waiting, without the tool | yes | no such event |
| `PostToolUse` | the approved tool has run: working | yes | yes |
| `PostToolUseFailure` | the same, for a tool that failed | yes | not used |
| `Stop` | finished, your turn | yes | yes |
| `SessionEnd` | removed from the list | 1.0.85 or later | yes |

The version numbers come from Claude Code's changelog. What has been tried for real:

- **Claude Code 2.1.347** on macOS: prompt, finished turn, session name, process.
- **Codex 0.177.4**: kiu follows its documented hook format, but a complete session has not
  been tried yet. Reports are welcome.
- **Linux**: automated tests only.

kiu ignores events and fields it does not know, so a newer agent cannot break it: at worst
a state is missing. A hook that fails never stops the agent.

## Manual install

You need the [GitHub CLI](https://cli.github.com), logged in (`gh auth login`). Paste the
whole block, on macOS or Linux. Each step runs only if the previous one succeeded, so
nothing is installed when the checksum does not match:

```sh
v=v0.4.0
os=$(uname -s | tr 'A-Z' 'a-z')
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
a="kiu_${v}_${os}_${arch}"
gh release download "$v" -R 1801-DevTeam/kiu -p "$a.tar.gz" -p checksums.txt --clobber &&
  grep " $a.tar.gz\$" checksums.txt > kiu.sha256 &&
  if command -v shasum >/dev/null; then shasum -a 256 -c kiu.sha256; else sha256sum -c kiu.sha256; fi &&
  tar -xzf "$a.tar.gz" &&
  mkdir -p ~/.local/bin &&
  install -m 0755 "$a/kiu" ~/.local/bin/kiu &&
  export PATH="$HOME/.local/bin:$PATH" &&
  kiu --version
```

Then connect your agents with `kiu hook install`.

To find `kiu` in new terminals too, `~/.local/bin` must be on your `PATH`: if it is not,
add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile (`~/.zshrc` on macOS,
usually `~/.bashrc` on Linux).

The macOS binaries are not signed. If macOS blocks the downloaded file, remove the
quarantine flag after checking the checksum: `xattr -d com.apple.quarantine ~/.local/bin/kiu`.

Or build from source (Go 1.25 or later): `go install github.com/1801-DevTeam/kiu/cmd/kiu@latest`.
Go puts it in `~/go/bin` (or `$GOBIN`), which must be on your `PATH`.

## Uninstall

First delete the entries that run `kiu hook` or `kiu statusline` from `~/.claude/settings.json`,
`~/.codex/hooks.json` and `~/.codex/config.toml`. Then remove the program with
`brew uninstall kiu && brew untap 1801-devteam/kiu`, or delete the binary if you
installed it by hand. Last, delete the folders `~/.config/kiu` and `~/.local/state/kiu`.

If you set `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_CONFIG_HOME` or `XDG_STATE_HOME`, look in
those directories instead.

## Releasing

Maintainers: add a `## vX.Y.Z` section to [CHANGELOG.md](CHANGELOG.md), merge, then push
the tag `vX.Y.Z` on `main`. The release workflow runs the CI checks, builds the archives
with `scripts/release-build.sh` and publishes them with `checksums.txt`.

The Homebrew formula needs those checksums, so it follows in a second pull request. Until
it is merged, `brew` keeps installing the previous version:

```sh
v=vX.Y.Z
gh release download "$v" -R 1801-DevTeam/kiu -p checksums.txt -O checksums.txt &&
  scripts/formula.sh "$v" < checksums.txt > Formula/kiu.rb.new &&
  mv Formula/kiu.rb.new Formula/kiu.rb && rm checksums.txt
```

## Licence

`kiu` is free and open source, under the [MIT licence](LICENSE). Copyright (c) 2026 [18]01.

- **You may** use it, also at work and in commercial products, change it, share it and sell
  copies of it.
- **You must** keep the copyright notice and the licence text in the copies you share.
- **There is no warranty**: it is provided as is, and the authors are not liable for damage
  that comes from using it.

This is a summary; the [LICENSE](LICENSE) file is what counts.

The program includes open source software by others, mainly
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss), under the MIT and BSD licences. Their
texts are in the `NOTICE` file of each release archive, from v0.5.2.

`kiu` is an independent project, not affiliated with GitHub, Anthropic or OpenAI. Their
names belong to their owners.
