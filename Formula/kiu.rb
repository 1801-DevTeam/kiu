# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.3.0/kiu_v0.3.0_darwin_arm64.tar.gz"
      sha256 "2094778207a6310bbcf157ba005dc013ef794ad2244c283af317e5ac1d0d53c1"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.3.0/kiu_v0.3.0_darwin_amd64.tar.gz"
      sha256 "eb12788f1b119d97a6ffd55d19d29fcdb878b49a64dfccfd04b2a05e90e269b6"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.3.0/kiu_v0.3.0_linux_arm64.tar.gz"
      sha256 "7d23a4539a380389354d774f625986e3a87b77cc969c0b2a28a8e6bca9b74275"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.3.0/kiu_v0.3.0_linux_amd64.tar.gz"
      sha256 "e48d2613af1f0119590bc8fcc6e962434b04686a31f452caecfb93b6ea98f032"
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
