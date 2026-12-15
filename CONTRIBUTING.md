# Contributing

Bugs: open an [issue](https://github.com/1801-DevTeam/kiu/issues/new/choose). Security
problems: see the [security policy](SECURITY.md), not a public issue. For a new feature, open
an issue before writing code, so we can agree on it first.

## Build and test

You need Go 1.27.5 or later.

```sh
go build -o kiu ./cmd/kiu
go test -race ./...
```

CI runs on Linux only: maintainers also test on a Mac before merging. It also runs these:

```sh
gofmt -l .                        # must print nothing
go vet ./...
./scripts/check-no-network.sh
./scripts/notice.sh > /dev/null   # licences of the dependencies
```

## Rules

A pull request that breaks one of these is not merged:

- **No network code.** No package may import a networking library, dependencies included.
  GitHub is read only through the `gh` command.
- **Read-only on GitHub.** `kiu` never changes anything there.
- **No prompts or messages on disk**, nor tool input or transcripts.
- **Tests never touch your real files.** Set `HOME` and the `XDG_*`, `CLAUDE_CONFIG_DIR` and
  `CODEX_HOME` variables to `t.TempDir()` or empty, as the existing tests do.

Keep pull requests small, with a test for each change in behaviour, and update `docs/` when
users will notice it. Code and documentation are in English. Contributions are released under
the [MIT licence](LICENSE).
