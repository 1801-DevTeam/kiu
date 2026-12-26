# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.8.0/kiu_v0.8.0_darwin_arm64.tar.gz"
      sha256 "6cd43336ebc09e1eae66eec9cd3cfb8521a74c755d950b4cee03f175facc0a26"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.8.0/kiu_v0.8.0_darwin_amd64.tar.gz"
      sha256 "b51ba7ba150764373e96a546b391aa509abe03dadcfc2133037b88835dbafdd2"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.8.0/kiu_v0.8.0_linux_arm64.tar.gz"
      sha256 "fe8b1af96aad20e9e95f559d2bb591b84209c13eee30774d863f1f21476928ec"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.8.0/kiu_v0.8.0_linux_amd64.tar.gz"
      sha256 "c26a6bd9b2cfad055017b67e3c7b7358dc37ed61224f12ee1492f9b68d5f4735"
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
