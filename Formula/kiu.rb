# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.1.1/kiu_v0.1.1_darwin_arm64.tar.gz"
      sha256 "68a6d0c213a63d48873a05aca9df58af8575bbb65770f36d3c57d554c52789cf"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.1.1/kiu_v0.1.1_darwin_amd64.tar.gz"
      sha256 "84a071b0efefd1c323854e82841a12bf81fc7a3b8825076489b271935e36be7e"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.1.1/kiu_v0.1.1_linux_arm64.tar.gz"
      sha256 "cd85bc94ae4ff05338053d1a46d2113d06c78b9405cfccafd76ec79146c92987"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.1.1/kiu_v0.1.1_linux_amd64.tar.gz"
      sha256 "531d4f0013041a51d5689ad69d8382cb3afe0cf2288e76e3801b7a155ec8680e"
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
