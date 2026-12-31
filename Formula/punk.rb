# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.7.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.7.0/punk-records_v0.7.0_darwin_arm64.tar.gz"
      sha256 "2d420b9f8f4a81e13c24b9a74fe8e08ca0a724c123e20dd7e9bdc9e47f98fe81"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.7.0/punk-records_v0.7.0_darwin_amd64.tar.gz"
      sha256 "89f400437e8de3ee4b1ab159f49a4da7abc4702fc3e9ba0fafd68322b5ee4199"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.7.0/punk-records_v0.7.0_linux_arm64.tar.gz"
      sha256 "a5e83a24e62cfd76679cecaaeabcbb7672c5710cee8141f1561a278efd65e951"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.7.0/punk-records_v0.7.0_linux_amd64.tar.gz"
      sha256 "4ade2e472123774fbc55cd9989b437c0050770d59686687f163acebcf41ac20d"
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
