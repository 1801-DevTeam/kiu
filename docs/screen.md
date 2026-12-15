# The live screen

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
  [Deploys](options.md#deploys)); the same state is part of the ready-to-merge rule.

## Start screen

At the start kiu shows its logo and your main settings while the first data arrives, and
stays there until you press a key: `o` opens the options, `q` quits, any other key goes on.
`start_screen = false` turns it off.

## Views and colours

Under the totals, one line shows how much of your Claude and Codex subscriptions is used
(see [AI limits](agents.md#ai-limits)).

Views keep only part of the screen: `all` (default), `prs`, `agents`, `ci`. Pass one
as an argument (`kiu prs`, also with `--once`, which prints plain text and its progress on
stderr when that is a terminal) or press `1`–`4` in the live screen.

Every row starts with a status word, so colour is never the only signal: `ready`
(green), `blocked` (amber), `failing` (red), `running` (blue), dimmed for low-priority
or stale items. Colours read on dark and light backgrounds; `NO_COLOR=1` turns them off.

## Refresh

GitHub is read every `refresh_seconds` in the background (at most 4 `gh` processes at
once). The first time the screen fills in as the data arrives; later refreshes keep the last
complete data until the new one is ready, and the boxes keep their size
unless one appears or disappears (Runners, Release / deploy) or an error is shown. Agents are re-read every 2 seconds.

## Keys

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

[Back to the README](../README.md)
