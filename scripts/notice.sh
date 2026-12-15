#!/bin/sh
# Prints the licences of Go and of every module compiled into kiu: they ask to
# travel with the binary. Fails if one is missing.
set -eu

cd "$(dirname "$0")/.."
licence() { # name, folder
  for f in "$2"/LICENSE* "$2"/LICENCE* "$2"/COPYING*; do
    [ -f "$f" ] || continue
    printf '\n================ %s ================\n\n' "$1"
    cat "$f"
    return
  done
  echo "no licence file for $1" >&2
  return 1
}

echo "kiu is released under the MIT licence (see LICENSE). It includes the software below,"
echo "each part under its own licence."
goroot=$(go env GOROOT)
[ -f "$goroot/LICENSE" ] || goroot=$goroot/.. # where Homebrew keeps it
licence "Go" "$goroot"
list() { # system; not in a pipe, which would hide a failure
  GOOS=$1 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/kiu
}
mac=$(list darwin)
linux=$(list linux)
modules=$(printf '%s\n%s\n' "$mac" "$linux" | sort -u | sed '/^$/d')
[ -n "$modules" ]
printf '%s\n' "$modules" | while read -r path version dir; do licence "$path $version" "$dir"; done
