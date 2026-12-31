# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "0.8.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.8.0/punk-records_v0.8.0_darwin_arm64.tar.gz"
      sha256 "168e29494461d4cf83a74da99ddbf0b69ae4c66046f83cd9333119510b29c644"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.8.0/punk-records_v0.8.0_darwin_amd64.tar.gz"
      sha256 "6d29211f674a010713cbbd86bb09ca0d6d2f62d30899c44d29cc29f0e524782f"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/vss-island/punk-records/releases/download/v0.8.0/punk-records_v0.8.0_linux_arm64.tar.gz"
      sha256 "1e1c570955449dcfbdb1c90b5fa118a10c90e745277b8a5ffa0ffaa42e9e1156"
    end
    on_intel do
      url "https://github.com/vss-island/punk-records/releases/download/v0.8.0/punk-records_v0.8.0_linux_amd64.tar.gz"
      sha256 "7dd0aa28979b91f59c01b652aa919347b7570d5050ce16a315717fa8d6205332"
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
