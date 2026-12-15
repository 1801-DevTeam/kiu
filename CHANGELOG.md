# Changelog

## v0.1.1

- **Fix:** Claude Code sessions that had simply finished a turn showed as "waiting for
  your answer". Claude sends its `idle_prompt` notification after any turn left alone
  for about a minute, so kiu now ignores it: only a permission request counts as
  waiting. Sessions recorded by v0.1.0 in that state read as "finished, your turn".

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
