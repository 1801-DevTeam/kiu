# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiucli"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.5.0/kiu_v0.5.0_darwin_arm64.tar.gz"
      sha256 "9d8c27e4b0e405fae76a542d3323c6c1ae0a13be5521d567c8bbbb99b79ee6c9"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.5.0/kiu_v0.5.0_darwin_amd64.tar.gz"
      sha256 "b64dc8339d617704af80173632bb54bb50d131f558c9ffbe00ac6b2e5989a8c2"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.5.0/kiu_v0.5.0_linux_arm64.tar.gz"
      sha256 "f1e01b407552151c0c0ff383b4bfe4e653ce67fc8b4a7c6849fef23706942588"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiucli/releases/download/v0.5.0/kiu_v0.5.0_linux_amd64.tar.gz"
      sha256 "ece3320d8ee22eeedbf72c507dfafe4f2c48c7b510797bffa9d2aded3af9bbf3"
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
