# kiucli

`kiu` is a terminal screen, in the spirit of btop, that shows everything currently
waiting on you: AI agent sessions waiting for a human, pull requests and their approval
state, GitHub Actions runs, self-hosted runners and the latest deploys.

**Status:** early development. The plan is in [`.planning/PLAN.md`](.planning/PLAN.md).

## Privacy

`kiu` runs entirely on your machine. It opens no network connection of its own: GitHub
data comes only from your installed [GitHub CLI](https://cli.github.com) (`gh api`,
read-only calls, with your existing `gh` login). No telemetry, no update check. CI fails
if any package imports a networking library.

## Try it

```sh
go build -o kiu ./cmd/kiu
./kiu --once     # plain-text snapshot
./kiu --json     # the same snapshot as JSON
```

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

**Claude Code** — in `~/.claude/settings.json`:

```json
{
  "hooks": {
    "Notification":      [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PermissionRequest": [{ "matcher": "*", "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "UserPromptSubmit":  [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "Stop":              [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "SessionEnd":        [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }]
  }
}
```

**Codex** — in `~/.codex/config.toml`, for finished turns:

```toml
notify = ["kiu", "hook", "codex"]
```

and in `~/.codex/hooks.json` (same format as Claude Code's `hooks` object), for
permission requests and session state: `PermissionRequest`, `UserPromptSubmit`, `Stop`
and `SessionEnd`, each running `kiu hook codex`.

**What is stored**, per session, in `$XDG_STATE_HOME/kiu/agents/` (default
`~/.local/state/kiu/agents/`, mode 0700, files 0600): the agent, a hash of the session
id, the working directory, the state (needs permission, waiting for input, working,
turn finished), the tool name of a permission request, and the time. Prompts, messages,
tool input and transcripts are never stored; the line kiu shows is built from the state
and the tool name. Sessions idle for longer than `stale_hours` are marked stale; after
twice that they are deleted.

## Licence

MIT
