# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.1/kiu_v0.2.1_darwin_arm64.tar.gz"
      sha256 "b248e456a208049c8143d26f1f14029814c2a6abeccf381ce010a010b52b6e13"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.1/kiu_v0.2.1_darwin_amd64.tar.gz"
      sha256 "6abbee41c3563e9c73bbcea5263f73ea3173f2c6d9356d23ffe288b6faf12216"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.1/kiu_v0.2.1_linux_arm64.tar.gz"
      sha256 "0232aeabdece785480d57728272c3efaab4d89b3ba8ced77ad74d5d4fc12fb9d"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.1/kiu_v0.2.1_linux_amd64.tar.gz"
      sha256 "b3af7be23a1eb64ca23a039053d13c180401453304b1dbfb4b556882a7b5840d"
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
