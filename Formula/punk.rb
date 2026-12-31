# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.9.1"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.1/punk-records_v0.9.1_darwin_arm64.tar.gz"
      sha256 "db9c803e06478082887dffe95b19363aa237f407882abb4235a9401b6f334fbf"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.1/punk-records_v0.9.1_darwin_amd64.tar.gz"
      sha256 "9ae59c8ab3a0ad2a3a4c7abdff39117866a73eef903c64fc7188ad8aae21edf2"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.1/punk-records_v0.9.1_linux_arm64.tar.gz"
      sha256 "e0fca0b61bcb83284b7ea54d68788bdc0e3fd7a54de242b55d422d598e9fe93d"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.9.1/punk-records_v0.9.1_linux_amd64.tar.gz"
      sha256 "d4b68fc7adcb3e737ccbd6c4e9f468e08fa380fcfe75897048ff6549591aa9ca"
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
