#!/bin/sh
# Fails if any package of the module, directly or through its dependencies,
# imports a networking package. kiu must open no connection of its own: GitHub
# is reached only through the user's `gh` command.
set -eu

# net/url and net/netip are not listed: they only parse URLs and IP addresses
# and open nothing. The terminal libraries reach them through URL parsing
# (as does the standard text/template). Everything that can open a connection
# (net itself, http, rpc, smtp, tls, x/net) stays forbidden.
forbidden='^(net|net/http|net/http/.*|net/rpc|net/rpc/.*|net/smtp|net/mail|net/textproto|crypto/tls|crypto/tls/.*|golang\.org/x/net(/.*)?|vendor/golang\.org/x/net(/.*)?)$'

found=0
for pkg in $(go list ./...); do
  hits=$(go list -deps "$pkg" | grep -E "$forbidden" || true)
  if [ -n "$hits" ]; then
    echo "network package reachable from $pkg:" >&2
    echo "$hits" | sed 's/^/  /' >&2
    found=1
  fi
done
# Test packages too: tests must not touch the network either.
hits=$(go list -test -deps ./... | grep -E "$forbidden" || true)
if [ -n "$hits" ]; then
  echo "network package reachable from tests:" >&2
  echo "$hits" | sed 's/^/  /' >&2
  found=1
fi
[ "$found" -eq 0 ] && echo "no network packages imported"
exit "$found"
