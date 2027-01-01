# Options

Press `o` in the live screen to change the settings: what to watch, deploys, when a pull
request counts as ready, agents, start and refresh. Each group and each setting is explained
there, and a value that cannot work is refused at once. `s` saves and starts the screen again with the new settings; nothing is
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
notifications = false            # true: desktop notification when an agent asks for permission or an answer
start_screen = true              # false: no logo and main settings at the start
ai_limits = true                 # false: no line with the Claude and Codex limits
require_approval = true          # false: a pull request can be ready without an approval
worktree_roots = []              # folders the worktrees view searches; empty: your home folder

# Optional: let a comment count as approval for the current head commit.
[approval_comment]
enabled = false
authors = []                     # empty: OWNER, MEMBER or COLLABORATOR
sha_pattern = "commit: {sha}"
approve = "APPROVED: yes"
reject = "APPROVED: no"
```

## Ready rules

The ready rules (`require_approval` and `approval_comment`) only decide which pull requests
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

## Deploys

`deploy_workflow` and `deploy_repos` tell kiu which workflow deploys each repository: see
[Actions, runners and deploys](actions.md#deploys).

[Back to the README](../README.md)
