# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.6.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.6.0/punk-records_v0.6.0_darwin_arm64.tar.gz"
      sha256 "c216cd42e3b45c6440e71e9f571907dccf15a70ac55d5974dce9451f86831d70"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.6.0/punk-records_v0.6.0_darwin_amd64.tar.gz"
      sha256 "f8d94db249913c71f793abccb267e45c4846ef475b2b25d831c472d85dc0325f"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.6.0/punk-records_v0.6.0_linux_arm64.tar.gz"
      sha256 "b81a134c5544a41657686b32b0a0c0faf2d503de802729c8b90ad4a49b66306b"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.6.0/punk-records_v0.6.0_linux_amd64.tar.gz"
      sha256 "d5b521982e12ae68c691e93624f0cb075d030b1a4702fa988b26ecb3eff71d9d"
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
