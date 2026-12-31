# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.10.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.10.0/punk-records_v0.10.0_darwin_arm64.tar.gz"
      sha256 "4eb29391d065f7edc88b3267f5ae883656280580275679fde897d2f8cb223b43"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.10.0/punk-records_v0.10.0_darwin_amd64.tar.gz"
      sha256 "e4c0489f35346fa5586a867f4ece8703cdcf2fe1735058d11005ed636aae05ab"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.10.0/punk-records_v0.10.0_linux_arm64.tar.gz"
      sha256 "0855d8a49af966b7c9e462918342eeb8855205bd2ce30c0dc2492bbc014e077d"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.10.0/punk-records_v0.10.0_linux_amd64.tar.gz"
      sha256 "52d333b023fe2ec0ebc168edd7995719f904cfee0707d6c83cdf31725dd56885"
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
