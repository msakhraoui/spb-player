#!/bin/sh
set -eu

REPO="msakhraoui/spb-player"
BIN="spb"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-latest}"

fail() {
  echo "error: $*" >&2
  exit 1
}

need() {
  command -v "$1" >/dev/null 2>&1 || fail "missing required command: $1"
}

detect_os() {
  case "$(uname -s)" in
  Linux*) echo "linux" ;;
  Darwin*) echo "darwin" ;;
  *) fail "unsupported OS: $(uname -s) (Linux and macOS only)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
  x86_64 | amd64) echo "amd64" ;;
  arm64 | aarch64) echo "arm64" ;;
  *) fail "unsupported architecture: $(uname -m)" ;;
  esac
}

need uname
need tar
need curl

OS="$(detect_os)"
ARCH="$(detect_arch)"
ASSET="${BIN}_${OS}_${ARCH}.tar.gz"

if [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

URL="${BASE_URL}/${ASSET}"
SUMS_URL="${BASE_URL}/checksums.txt"

TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT INT TERM

echo "Installing ${BIN} (${OS}/${ARCH}) from ${BASE_URL}"

curl -fsSL "$URL" -o "$TMPDIR/$ASSET" || fail "failed to download $URL"
curl -fsSL "$SUMS_URL" -o "$TMPDIR/checksums.txt" || fail "failed to download $SUMS_URL"

# Verify checksum when a sha256 tool is available.
EXPECTED="$(awk -v f="$ASSET" '$2 == f || $2 == "*"f { print $1; exit }' "$TMPDIR/checksums.txt")"
if [ -n "$EXPECTED" ]; then
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "$TMPDIR/$ASSET" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "$TMPDIR/$ASSET" | awk '{print $1}')"
  else
    ACTUAL=""
    echo "warning: no sha256sum/shasum found, skipping checksum verification" >&2
  fi
  if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
    fail "checksum mismatch for $ASSET (expected $EXPECTED, got $ACTUAL)"
  fi
else
  echo "warning: no checksum entry for $ASSET, skipping verification" >&2
fi

tar -xzf "$TMPDIR/$ASSET" -C "$TMPDIR"

# Archive may contain ./spb or spb at root.
EXTRACTED="$(find "$TMPDIR" -maxdepth 2 -type f -name "$BIN" | head -n1 || true)"
[ -n "$EXTRACTED" ] || fail "could not find $BIN inside $ASSET"

mkdir -p "$INSTALL_DIR"
install -m 0755 "$EXTRACTED" "$INSTALL_DIR/$BIN"

echo "Installed $INSTALL_DIR/$BIN"

case ":$PATH:" in
*":$INSTALL_DIR:"*) ;;
*)
  echo
  echo "Note: $INSTALL_DIR is not on your PATH. Add it:"
  echo "  bash/zsh:  echo 'export PATH=\"$INSTALL_DIR:\$PATH\"' >> ~/.profile"
  echo "  fish:      fish_add_path $INSTALL_DIR"
  ;;
esac

if ! command -v mpv >/dev/null 2>&1; then
  echo
  echo "mpv is required to play audio. Install it:"
  echo "  Debian/Ubuntu: sudo apt install mpv"
  echo "  Arch:          sudo pacman -S mpv"
  echo "  Fedora:        sudo dnf install mpv"
  echo "  macOS:         brew install mpv"
fi

if ! command -v yt-dlp >/dev/null 2>&1; then
  echo
  echo "yt-dlp is recommended so mpv can play YouTube URLs:"
  echo "  Debian/Ubuntu: sudo apt install yt-dlp"
  echo "  Arch:          sudo pacman -S yt-dlp"
  echo "  Fedora:        sudo dnf install yt-dlp"
  echo "  macOS:         brew install yt-dlp"
fi

echo
echo "Run: spb"
