# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.0/kiu_v0.7.0_darwin_arm64.tar.gz"
      sha256 "1fa9162d8a23bdf65fd5c008ad28b922d49affac7fc9355020d4b79586a5d9f0"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.0/kiu_v0.7.0_darwin_amd64.tar.gz"
      sha256 "eae43e1ca179c54f5e39da0572dcb5b1929f7afbc27af756bc09352c26b0ec6d"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.0/kiu_v0.7.0_linux_arm64.tar.gz"
      sha256 "092c8a557135bbb1e2c62971c1d0096bef4722bdce7ffd4a34c2ff93383e2223"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.0/kiu_v0.7.0_linux_amd64.tar.gz"
      sha256 "1fcb602ddbe669c5d8730270dfefe13f95ddbb1c382f4d6418d0e77e19ab411c"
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
