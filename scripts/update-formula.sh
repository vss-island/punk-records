#!/usr/bin/env bash
# Writes the Homebrew formula for a release: scripts/update-formula.sh v0.5.0 dist/checksums.txt
set -euo pipefail

tag="$1"
checksums="$2"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

sha() {
  awk -v file="punk-records_${tag}_$1.tar.gz" '$2 == file {print $1; found = 1} END {exit !found}' "${checksums}" ||
    { echo "${checksums} has no archive of ${tag} for $1" >&2; return 1; }
}

darwin_arm64="$(sha darwin_arm64)"
darwin_amd64="$(sha darwin_amd64)"
linux_arm64="$(sha linux_arm64)"
linux_amd64="$(sha linux_amd64)"
base="https://github.com/vss-island/punk-records/releases/download/${tag}/punk-records_${tag}"

cat > "${root}/Formula/punk.rb" <<FORMULA
# Written by scripts/update-formula.sh at each release.
class Punk < Formula
  desc "CLI and MCP adapter for Punk Records, shared memory for AI agents"
  homepage "https://vss-island.github.io/punk-records/"
  version "${tag#v}"
  license "MIT"

  on_macos do
    on_arm do
      url "${base}_darwin_arm64.tar.gz"
      sha256 "${darwin_arm64}"
    end
    on_intel do
      url "${base}_darwin_amd64.tar.gz"
      sha256 "${darwin_amd64}"
    end
  end

  on_linux do
    on_arm do
      url "${base}_linux_arm64.tar.gz"
      sha256 "${linux_arm64}"
    end
    on_intel do
      url "${base}_linux_amd64.tar.gz"
      sha256 "${linux_amd64}"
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
FORMULA
