# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.11.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.11.0/punk-records_v0.11.0_darwin_arm64.tar.gz"
      sha256 "b90b77255d22cf7ee13b1f2a6c5f2775c5d4485faadb62bca6b471bdc3521f59"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.11.0/punk-records_v0.11.0_darwin_amd64.tar.gz"
      sha256 "44d7eab003633a5f981b100498d20916a080bbeebf4ca09858f49234a494815d"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.11.0/punk-records_v0.11.0_linux_arm64.tar.gz"
      sha256 "3ae80e9e4ad394bb0cf319f9ad953f559118801fe462b2a765fa62807a76f9f8"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.11.0/punk-records_v0.11.0_linux_amd64.tar.gz"
      sha256 "804d0ad6487f0d294f51fd0e43e88bb6b4f2ae547a39a604442262d485b74e5e"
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
