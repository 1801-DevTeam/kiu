# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.4.0/kiu_v0.4.0_darwin_arm64.tar.gz"
      sha256 "d7c951c81fe5fb9a3bcefaf7b413a71bbc9880abcd6bf2ba160acc112cf052ea"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.4.0/kiu_v0.4.0_darwin_amd64.tar.gz"
      sha256 "3ac311443b1324bbfd4565999d79d2c419723e637c8a0816fea1a97c32860428"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.4.0/kiu_v0.4.0_linux_arm64.tar.gz"
      sha256 "6a964a9281ddaeae24267160730a75f6cc7c8cfb8560ccc810d3f32085a53173"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.4.0/kiu_v0.4.0_linux_amd64.tar.gz"
      sha256 "80bac0c906376201165499f820e5daad92149640bf708dc614bb68c2a9c2edb3"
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
