# Written by scripts/formula.sh after each release; do not edit by hand.
class Kiu < Formula
  desc "Terminal screen of what waits on you: AI agents, pull requests, CI"
  homepage "https://github.com/1801-DevTeam/kiu"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.9.0/kiu_v0.9.0_darwin_arm64.tar.gz"
      sha256 "95a09f5a75a940b2047daf05eee40afc86b8713202dacef6055d0f05f2147497"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.9.0/kiu_v0.9.0_darwin_amd64.tar.gz"
      sha256 "c99e6caf508d939da96947c17f71535cf815acb18233527656092387074e60e9"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.9.0/kiu_v0.9.0_linux_arm64.tar.gz"
      sha256 "59ca2dbb25036c382e18fdc4dfd86615189e7b83f705e7c0dd43ccb8dd99d7bf"
    end
    on_intel do
      url "https://github.com/1801-DevTeam/kiu/releases/download/v0.9.0/kiu_v0.9.0_linux_amd64.tar.gz"
      sha256 "4ce8709002d2c7b8e55dd250e8ddcd49ea8ba002b6fd951e19381457091ee4be"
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
