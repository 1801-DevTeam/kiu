# Manual install

You need the [GitHub CLI](https://cli.github.com), logged in (`gh auth login`). Paste the
whole block, on macOS or Linux. Each step runs only if the previous one succeeded, so
nothing is installed when the checksum does not match:

```sh
v=$(gh release view -R 1801-DevTeam/kiu --json tagName -q .tagName)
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

On a Mac you need macOS 13 or later.

Or build from source (Go 1.27.5 or later): `go install github.com/1801-DevTeam/kiu/cmd/kiu@latest`.
Go puts it in `~/go/bin` (or `$GOBIN`), which must be on your `PATH`.

## Uninstall

First delete the entries that run `kiu hook` or `kiu statusline` from `~/.claude/settings.json`,
`~/.codex/hooks.json` and `~/.codex/config.toml`. Then remove the program with
`brew uninstall kiu && brew untap 1801-devteam/kiu`, or delete the binary if you
installed it by hand. Last, delete the folders `~/.config/kiu` and `~/.local/state/kiu`.

If you set `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_CONFIG_HOME` or `XDG_STATE_HOME`, look in
those directories instead.

[Back to the README](../README.md)
