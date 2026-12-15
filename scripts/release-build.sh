#!/bin/sh
# Builds the release archives and their checksums in dist/.
# Usage: scripts/release-build.sh v0.1.0
set -eu

version="${1:-}"
# One line only: grep alone would accept a valid line among others.
if [ "$(printf '%s' "$version" | wc -l)" -ne 0 ] ||
  ! printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "usage: $0 vMAJOR.MINOR.PATCH" >&2
  exit 2
fi

cd "$(dirname "$0")/.."
rm -rf dist
mkdir -p dist
./scripts/notice.sh > dist/NOTICE
for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  os=${target%/*}
  arch=${target#*/}
  name="kiu_${version}_${os}_${arch}"
  mkdir -p "dist/$name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -mod=readonly -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "dist/$name/kiu" ./cmd/kiu
  cp LICENSE README.md dist/NOTICE "dist/$name/"
  mkdir "dist/$name/docs"
  cp docs/*.md "dist/$name/docs/"
  tar -C dist -czf "dist/$name.tar.gz" "$name"
  rm -r "dist/${name:?}"
done
rm dist/NOTICE
(cd dist && sha256sum ./*.tar.gz 2>/dev/null || shasum -a 256 ./*.tar.gz) |
  sed 's| \./| |' > dist/checksums.txt.tmp
mv dist/checksums.txt.tmp dist/checksums.txt
cat dist/checksums.txt
