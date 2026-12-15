# kiu

`kiu` is a terminal screen, in the spirit of btop, that shows everything currently
waiting on you: AI agent sessions waiting for a human, pull requests and their approval
state, GitHub Actions runs, self-hosted runners and the latest deploys.

![kiu: agents, pull requests ready to merge or blocked, Actions, runners and deploys on one screen](docs/kiu.png)

It runs on macOS and Linux, for github.com only (not GitHub Enterprise Server).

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
settings and asks before writing; see [Agents](docs/agents.md). Skip it if you use neither.
Then run `kiu`.

Update with `brew update && brew upgrade kiu`. No Homebrew? See
[Manual install](docs/install.md).

## First run

```sh
kiu              # live screen
kiu prs          # only pull requests (views: all, prs, agents, ci)
kiu --once       # plain-text snapshot (progress on stderr when it is a terminal)
kiu agents --once
kiu --json       # the whole snapshot as JSON
kiu hook install # connect Claude Code and Codex
```

What needs you comes first: agents waiting for you and pull requests ready to merge. Then the
other pull requests, each with the reason it is blocked, and at the bottom the running jobs,
your runners and the last deploys. `enter` opens the selected line, `o` the options, `?` the
help.

**Working alone?** GitHub does not let you approve your own pull requests, so with the
defaults yours never become ready: turn off "Require approval" in the options
([why](docs/options.md)).

## Documentation

- [The screen](docs/screen.md): boxes, views, colours and keys
- [Options](docs/options.md): the settings, the rules for "ready" and the deploys
- [Agents](docs/agents.md): connecting Claude Code and Codex, what is stored, AI limits
- [Install by hand, uninstall](docs/install.md)
- [Releasing](docs/releasing.md), for maintainers, and the [changelog](CHANGELOG.md)

## Privacy

`kiu` runs entirely on your machine.

- **No network code of its own.** It opens no connection, sends no telemetry and never
  checks for updates. CI fails if any package, dependencies included, imports a
  networking library (`net`, `net/http`, `crypto/tls`, ...); only the pure parsers
  `net/url` and `net/netip` are allowed.
- **GitHub is read through your [GitHub CLI](https://cli.github.com)**, with your
  existing `gh` login: read-only `gh api` calls for pull requests, reviews, checks,
  Actions runs and runners. Pages open in your browser only when you press `enter`. `kiu`
  never writes to GitHub and never reads your token.
- **What it keeps on disk**, all in your home directory: the optional config file
  (`~/.config/kiu/config.toml`), the agent session states written by the hooks
  (`~/.local/state/kiu/agents/`, see [Agents](docs/agents.md)) and the last limits
  of Claude (`~/.local/state/kiu/limits/`, see [AI limits](docs/agents.md#ai-limits)). The only free
  text in them is the name you gave a session. Prompts, messages, tool input and
  transcripts are never stored. GitHub data is kept in memory only.
- **Removing everything**: see [Uninstall](docs/install.md#uninstall).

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
