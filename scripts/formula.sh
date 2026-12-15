#!/bin/sh
# Prints the Homebrew formula for a published release; reads checksums.txt on stdin.
# Usage: scripts/formula.sh v0.2.0 < checksums.txt > Formula/kiu.rb
set -eu

version="${1:-}"
sums=$(cat)
sha() {
  hash=$(printf '%s\n' "$sums" | awk -v f="kiu_${version}_$1.tar.gz" '$2 == f {print $1}')
  # One line, 64 hex digits: anything else is a missing or repeated archive.
  if [ "${#hash}" -ne 64 ] || [ -n "$(printf '%s' "$hash" | tr -d '0-9a-f')" ]; then
    echo "no valid checksum for kiu_${version}_$1.tar.gz" >&2
    return 1
  fi
  printf '%s' "$hash"
}
darwin_arm64=$(sha darwin_arm64)
darwin_amd64=$(sha darwin_amd64)
linux_arm64=$(sha linux_arm64)
linux_amd64=$(sha linux_amd64)
url="https://github.com/1801-DevTeam/kiucli/releases/download/$version/kiu_$version"

cat <<RUBY
# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "${url}_darwin_arm64.tar.gz"
      sha256 "$darwin_arm64"
    end
    on_intel do
      url "${url}_darwin_amd64.tar.gz"
      sha256 "$darwin_amd64"
    end
  end

  on_linux do
    on_arm do
      url "${url}_linux_arm64.tar.gz"
      sha256 "$linux_arm64"
    end
    on_intel do
      url "${url}_linux_amd64.tar.gz"
      sha256 "$linux_amd64"
    end
  end

  def install
    bin.install "kiu"
  end

  def caveats
    <<~EOS
      Connect Claude Code and Codex (shows the changes and asks first):
        kiu hook install
    EOS
  end

  test do
    assert_match "kiu v#{version}", shell_output("#{bin}/kiu --version")
  end
end
RUBY
