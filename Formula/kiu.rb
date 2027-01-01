# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.11.0/kiu_v0.11.0_darwin_arm64.tar.gz"
      sha256 "938431f07fac7e596b895b987fa0301539a564f3d56b4e5bb60c9841ef46c94c"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.11.0/kiu_v0.11.0_darwin_amd64.tar.gz"
      sha256 "d58a22c3f1a3d99f0454565ab04b565e81a5b0305d115f84692b8cc98be329a1"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.11.0/kiu_v0.11.0_linux_arm64.tar.gz"
      sha256 "b1e74db9c35985689fd707261201dcc5c0545ff2127ab181b62fd234fe71e574"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.11.0/kiu_v0.11.0_linux_amd64.tar.gz"
      sha256 "2db5264041f14ff9f25a7fbcb88e2d02f43454e124f3eb6f34cc63368efd75ab"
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
