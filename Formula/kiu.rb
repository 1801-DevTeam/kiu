# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.2/kiu_v0.2.2_darwin_arm64.tar.gz"
      sha256 "af8e62f38678af735d61eb9fcfc47646bac2d117cc600eda1badbc2c837e2bf3"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.2/kiu_v0.2.2_darwin_amd64.tar.gz"
      sha256 "1b89c27143635d707ff4947f543e17dfa5ff328c3b09602450b409f8b5eee1cb"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.2/kiu_v0.2.2_linux_arm64.tar.gz"
      sha256 "709b872a590fbe991323c082c7e825015d325cea007095c2c30194ea41e1e027"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.2/kiu_v0.2.2_linux_amd64.tar.gz"
      sha256 "d7cffd635249b5568dbe82e9fbb87bee25f6b1e09f71060f0581e442ffc4e20e"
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
