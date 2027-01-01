# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.10.0/kiu_v0.10.0_darwin_arm64.tar.gz"
      sha256 "8b75803340169b58d320398d5a135c973587c847e4f71c2cdccf78c1b4c6eded"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.10.0/kiu_v0.10.0_darwin_amd64.tar.gz"
      sha256 "5d95de80ba33a0b31e9ea27510ad97f4b60b6ec243bbfed9e68ab6bae53be00a"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.10.0/kiu_v0.10.0_linux_arm64.tar.gz"
      sha256 "4ca351528409be25d7190b2ff5f99c4ec1de07d4ae1f32a9af4475db28e11efa"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.10.0/kiu_v0.10.0_linux_amd64.tar.gz"
      sha256 "81ffa43d6e8f22277d86137ab1d80c550113fbe54ef3c2716bb48418e58a93f4"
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
