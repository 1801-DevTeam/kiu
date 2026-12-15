# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.6.1/kiu_v0.6.1_darwin_arm64.tar.gz"
      sha256 "9f3cf20eb37c712374e9528fa96597012679857f21c49439d73e7c3bbbf2e641"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.6.1/kiu_v0.6.1_darwin_amd64.tar.gz"
      sha256 "e194533231eb43ce728e3bd3db61da781f6ef23cb2e0a08665945afdfd8ca74a"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.6.1/kiu_v0.6.1_linux_arm64.tar.gz"
      sha256 "22019ef1ea75526a6de30e801d15a89c8877fe962db697bea17a70aa4a44ebfd"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.6.1/kiu_v0.6.1_linux_amd64.tar.gz"
      sha256 "f673aad23209a59e6ff3c04185c8b540208b49b832d31998046fd1ca918ca6cb"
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
