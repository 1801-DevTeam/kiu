# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.0/kiu_v0.2.0_darwin_arm64.tar.gz"
      sha256 "36b7d12184e2a2e1434dbe81289b59004d31bfa4fba20957ce15a077319e6386"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.0/kiu_v0.2.0_darwin_amd64.tar.gz"
      sha256 "057bcca1a382d89acc38f6286a3b6c18b3d4ce754f85981e6f62061d52f236f9"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.0/kiu_v0.2.0_linux_arm64.tar.gz"
      sha256 "7be6e6b63d60e91ab7e8064c52a24671ee83c097b36340aa7316f34d214b9fd1"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.2.0/kiu_v0.2.0_linux_amd64.tar.gz"
      sha256 "3c2ff2002d449ec55d9fc78bc41c63dad10aeb999a8f6421b2fbe778888914c7"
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
