# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.9.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.0/punk-records_v0.9.0_darwin_arm64.tar.gz"
      sha256 "3041aee76853bb26e1915bc0eb90c8b18fc1158f2ada0964b355a06dcf91398f"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.0/punk-records_v0.9.0_darwin_amd64.tar.gz"
      sha256 "3ac8f92007ff8a15c589c33765d5324dcd16c364ead1a99a83e70c97d312630d"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.0/punk-records_v0.9.0_linux_arm64.tar.gz"
      sha256 "e6aacec4729964778e49cd01f158774c8fa7887bf8ccc5bf89e19dca3895a7a0"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.0/punk-records_v0.9.0_linux_amd64.tar.gz"
      sha256 "158bcc34c747c7139ac0479c9b56954580e141e204897b2ac8f689ef49aef0bb"
    end
  end

  def install
    bin.install "punk", "punk-mcp"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/punk version")
    assert_match version.to_s, shell_output("#{bin}/punk-mcp --version")
  end
end
