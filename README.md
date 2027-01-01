# kiu

`kiu` shows what is waiting on you, on one terminal screen: AI agents that need an answer,
pull requests ready to merge or blocked, GitHub Actions and the latest deploys.

![kiu: agents, pull requests ready to merge or blocked, Actions, runners and deploys on one screen](docs/kiu.png)

It is free, runs on macOS and Linux, and only reads from GitHub: it never changes anything
there. It works with github.com, not with GitHub Enterprise Server.

Site and guide: [kiucli.com](https://kiucli.com).

## Install

With [Homebrew](https://brew.sh):

```sh
brew tap 1801-devteam/kiu https://github.com/1801-DevTeam/kiu
brew install 1801-devteam/kiu/kiu
kiu hook install
```

Then run `kiu`.

- If you have never used the [GitHub CLI](https://cli.github.com), which is installed too, log
  in once with `gh auth login`.
- `kiu hook install` connects Claude Code and Codex: it shows what it would add to their
  settings and asks first ([more](docs/agents.md)). Skip it if you use neither.
- Keep the full name in the second command: Homebrew refuses the short `kiu` from a tap you
  have not trusted.

Update with `brew update && brew upgrade kiu`. No Homebrew? See
[Manual install](docs/install.md).

## First run

```sh
kiu          # the live screen
kiu prs      # only pull requests (also: kiu agents, kiu ci)
kiu worktrees  # git worktrees and repeated clones on this computer, with their disk space
kiu leftovers  # what tests left running (hidden browsers, test tmux servers, orphan programs); reports only
kiu --once   # print it once and exit
kiu --json   # the same data, as JSON
```

What needs you comes first: agents waiting for you and pull requests ready to merge. Then the
other pull requests, each with the reason it is blocked, and at the bottom the running jobs,
your runners and the last deploys. In every box, what is broken or waits for you is on top
and what is fine at the bottom. Keys `1`-`5` switch between all, agents, ci, prs and worktrees. `enter` opens the selected line, `o` the options, `?` the
help.

**Working alone?** GitHub does not let you approve your own pull requests, so with the
defaults yours never become ready: turn off "Require approval" in the options
([why](docs/options.md#ready-rules)).

## Documentation

- [The screen](docs/screen.md): boxes, views, colours and keys
- [Actions, runners and deploys](docs/actions.md): how to set them up and read them
- [Options](docs/options.md): the settings and the rules for "ready"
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
  transcripts are never stored. GitHub data, and the folders the worktrees view finds, are
  kept in memory only.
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
