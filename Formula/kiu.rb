# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.2/kiu_v0.7.2_darwin_arm64.tar.gz"
      sha256 "c4a29a99589844180c57fcad917ed67cb32d0bbe15ab43a94d4877e933b85afd"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.2/kiu_v0.7.2_darwin_amd64.tar.gz"
      sha256 "877e6581fcfc43fc6c9ec7232c4b22df211caa53a6dac2fa356b1520d2a1745a"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.2/kiu_v0.7.2_linux_arm64.tar.gz"
      sha256 "9f9716478d2d859bd8a0ecc62ffcb05645efa514aa4ccc11b3a1c8818907c223"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.7.2/kiu_v0.7.2_linux_amd64.tar.gz"
      sha256 "de12ea16e9c90b02e93b27d4da50cc505dd4e8f9411d69d5eca5b482beac677b"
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
