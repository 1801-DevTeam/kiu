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

# Optional: let a comment count as approval for the current head commit.
[approval_comment]
enabled = false
authors = []                     # empty: OWNER, MEMBER or COLLABORATOR
sha_pattern = "commit: {sha}"
approve = "APPROVED: yes"
reject = "APPROVED: no"
```

## Licence

MIT
