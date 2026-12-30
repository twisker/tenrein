#!/usr/bin/env sh
# TenRein one-line installer for macOS and Linux (FR-OPS-01):
#   curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
#
# Environment variables:
#   TENREIN_VERSION   Release tag to install (default: latest)
#   TENREIN_INSTALL   Install directory (default: ~/.local/bin)
set -eu

REPO="twisker/tenrein"
INSTALL_DIR="${TENREIN_INSTALL:-$HOME/.local/bin}"
VERSION="${TENREIN_VERSION:-latest}"

need() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "tenrein install: missing required command '$1'" >&2
    exit 1
  fi
}

need curl

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  darwin|linux) ;;
  *) echo "tenrein install: unsupported OS '$OS'" >&2; exit 1 ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "tenrein install: unsupported arch '$ARCH'" >&2; exit 1 ;;
esac

ASSET="tenrein-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
  SUM_URL="https://github.com/${REPO}/releases/latest/download/checksums.txt"
else
  URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
  SUM_URL="https://github.com/${REPO}/releases/download/${VERSION}/checksums.txt"
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading ${ASSET} (${VERSION})..."
if ! curl -fsSL "$URL" -o "${TMP}/tenrein"; then
  echo "Download failed (${URL})." >&2
  echo "If no prebuilt release exists yet, build from source:" >&2
  echo "  git clone https://github.com/${REPO}.git && cd tenrein && make build" >&2
  exit 1
fi

if curl -fsSL "$SUM_URL" -o "${TMP}/checksums.txt" 2>/dev/null; then
  EXPECTED="$(awk -v f="$ASSET" '$2 == f || $2 == ("*" f) {print $1; exit}' "${TMP}/checksums.txt")"
  if [ -n "$EXPECTED" ]; then
    if command -v sha256sum >/dev/null 2>&1; then
      ACTUAL="$(sha256sum "${TMP}/tenrein" | awk '{print $1}')"
    elif command -v shasum >/dev/null 2>&1; then
      ACTUAL="$(shasum -a 256 "${TMP}/tenrein" | awk '{print $1}')"
    else
      ACTUAL=""
    fi
    if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
      echo "Checksum mismatch! expected=${EXPECTED} actual=${ACTUAL}" >&2
      exit 1
    fi
    echo "Checksum verified."
  fi
fi

mkdir -p "$INSTALL_DIR"
chmod 0755 "${TMP}/tenrein"
mv "${TMP}/tenrein" "${INSTALL_DIR}/tenrein"
ln -sf "${INSTALL_DIR}/tenrein" "${INSTALL_DIR}/trn"

echo "Installed tenrein and trn to ${INSTALL_DIR}"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo ""
    echo "Add ${INSTALL_DIR} to your PATH, e.g.:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
echo ""
echo "Next steps:"
echo "  tenrein node install-service"
echo "  tenrein shim install claude codex"
echo "  tenrein doctor"
