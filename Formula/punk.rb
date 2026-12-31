# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.5.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.5.0/punk-records_v0.5.0_darwin_arm64.tar.gz"
      sha256 "465d37eeab0772f70d17c004e645e3ea6209f1511d190e669a7cdd063d45fa67"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.5.0/punk-records_v0.5.0_darwin_amd64.tar.gz"
      sha256 "8b632037f2bdab7895a5984f0e27e61bf8a744110d6de3baf315e5d7aad57b74"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.5.0/punk-records_v0.5.0_linux_arm64.tar.gz"
      sha256 "f22463396a8c024dc0b37efa5d3e31086d91a1c5310a9136d1fdf129893bfdc9"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.5.0/punk-records_v0.5.0_linux_amd64.tar.gz"
      sha256 "cf9432ecea536fcdb8c2d86bd22d7ad472d3036602b508b188ce1780c729d5a4"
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
