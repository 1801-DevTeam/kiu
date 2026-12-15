# Security policy

## Reporting a vulnerability

Please do not open a public issue. Report it privately on GitHub:
[Report a vulnerability](https://github.com/1801-DevTeam/kiu/security/advisories/new).

Say which version you use (`kiu --version`), your system, and how to reproduce the problem.
Leave out tokens, private repository names and the content of your agent sessions.

We answer in the report itself and publish an advisory when the fix is released.

## Supported versions

Only the [latest release](https://github.com/1801-DevTeam/kiu/releases/latest) gets fixes.
Update with `brew update && brew upgrade kiu`.

## What matters most

`kiu` promises to run on your machine, to only read from GitHub and to store no prompts or
messages ([Privacy](README.md#privacy)). Anything that breaks one of these promises is a
vulnerability, for example:

- `kiu` opens a connection of its own, or changes something on GitHub;
- a token, a prompt or a message ends up on disk or on the screen;
- text from a pull request or an agent session runs a command or controls the terminal;
- `kiu hook install` damages the settings of Claude Code or Codex.
