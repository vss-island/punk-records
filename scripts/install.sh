#!/bin/sh
# Installs the latest punk and punk-mcp on Linux or macOS:
#
#   curl -fsSL https://vss-island.github.io/punk-records/install.sh | sh
#
# PUNK_VERSION=v0.5.0 picks a release, and PUNK_INSTALL_DIR a directory other
# than ~/.local/bin. The docs site serves this file.
set -eu

fail() {
  echo "install.sh: $*" >&2
  exit 1
}

# Everything runs from main, so that a download cut off halfway does nothing.
main() {
  releases="https://github.com/vss-island/punk-records/releases"
  dir="${PUNK_INSTALL_DIR:-$HOME/.local/bin}"
  if [ -n "${PUNK_VERSION:-}" ]; then
    url="$releases/download/v${PUNK_VERSION#v}"
  else
    url="$releases/latest/download"
  fi

  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "only Linux and macOS are supported; for Windows, download the .zip from $releases" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "there is no release for $(uname -m)" ;;
  esac
  if command -v sha256sum >/dev/null; then
    sha256=sha256sum
  elif command -v shasum >/dev/null; then
    sha256="shasum -a 256"
  else
    fail "sha256sum or shasum is needed to check the download"
  fi

  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM

  # The checksums name the archives, and so the version.
  curl -fsSL -o "$tmp/checksums.txt" "$url/checksums.txt" || fail "could not download $url/checksums.txt"
  line="$(grep "_${os}_${arch}\.tar\.gz\$" "$tmp/checksums.txt")" || fail "the release has no archive for $os/$arch"
  want="${line%% *}"
  archive="${line##* }"
  name="${archive%.tar.gz}"

  echo "Downloading $archive"
  curl -fsSL -o "$tmp/$archive" "$url/$archive" || fail "could not download $url/$archive"
  got="$($sha256 "$tmp/$archive")"
  [ "${got%% *}" = "$want" ] || fail "$archive does not match its checksum, so nothing was installed"
  tar -xzf "$tmp/$archive" -C "$tmp"

  mkdir -p "$dir"
  for bin in punk punk-mcp; do
    # Renaming replaces a binary that is running, which copying over it can't.
    cp "$tmp/$name/$bin" "$dir/.$bin.new"
    chmod 755 "$dir/.$bin.new"
    mv -f "$dir/.$bin.new" "$dir/$bin"
  done
  echo "Installed punk and punk-mcp in $dir"

  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      echo "Your shell won't find them yet. Add this line to ~/.zshrc or ~/.bashrc, and open a new terminal:"
      echo "  export PATH=\"$dir:\$PATH\""
      ;;
  esac
}

main
