#!/usr/bin/env sh
# TenRein one-click installer for macOS and Linux (FR-OPS-01):
#   curl -fsSL https://raw.githubusercontent.com/twisker/tenrein/main/scripts/install.sh | sh
#
# Optional flags (when invoked as `... | sh -s -- <flags>`):
#   --mesh           Also download EasyTier and initialize mesh config
#   --controller     Initialize this machine as the multi-machine controller (root key + EasyTier)
#   --no-setup       Only install binaries without running `tenrein setup --yes`
#
# Environment variables:
#   TENREIN_VERSION  Release tag to install (default: latest)
#   TENREIN_INSTALL  Install directory (default: ~/.local/bin)
set -eu

REPO="twisker/tenrein"
INSTALL_DIR="${TENREIN_INSTALL:-$HOME/.local/bin}"
VERSION="${TENREIN_VERSION:-latest}"
RUN_SETUP=1
SETUP_FLAGS=""

for arg in "$@"; do
  case "$arg" in
    --no-setup) RUN_SETUP=0 ;;
    --mesh|--with-easytier) SETUP_FLAGS="$SETUP_FLAGS --mesh" ;;
    --controller) SETUP_FLAGS="$SETUP_FLAGS --controller" ;;
    --no-service) SETUP_FLAGS="$SETUP_FLAGS --no-service" ;;
  esac
done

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
HELPER_ASSET="tenrein-gui-helper-${OS}-${ARCH}"
TRAY_ASSET="tenrein-tray-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi
URL="${BASE_URL}/${ASSET}"
SUM_URL="${BASE_URL}/checksums.txt"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "Downloading ${ASSET} (${VERSION})..."
if ! curl -fsSL "$URL" -o "${TMP}/tenrein"; then
  echo "Prebuilt binary not found at ${URL}." >&2
  if command -v go >/dev/null 2>&1 && command -v git >/dev/null 2>&1; then
    echo "Go detected — building from source automatically..."
    git clone --depth 1 "https://github.com/${REPO}.git" "${TMP}/src"
    (cd "${TMP}/src" && CGO_ENABLED=0 go build -trimpath -o "${TMP}/tenrein" ./cmd/tenrein)
    if [ "$OS" = "darwin" ] && command -v swiftc >/dev/null 2>&1; then
      swiftc -O "${TMP}/src/helpers/macos/main.swift" -o "${TMP}/tenrein-gui-helper" 2>/dev/null || true
      swiftc -O -framework AppKit "${TMP}/src/helpers/macos/tray.swift" -o "${TMP}/tenrein-tray" 2>/dev/null || true
    elif [ "$OS" = "linux" ]; then
      (cd "${TMP}/src" && CGO_ENABLED=0 go build -trimpath -o "${TMP}/tenrein-gui-helper" ./helpers/linux) 2>/dev/null || true
    fi
  else
    echo "Install Go 1.26+ or check https://github.com/${REPO}/releases" >&2
    exit 1
  fi
else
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
  # Optional companion GUI & tray helpers from the same release (non-fatal if absent).
  curl -fsSL "${BASE_URL}/${HELPER_ASSET}" -o "${TMP}/tenrein-gui-helper" 2>/dev/null || true
  if [ "$OS" = "darwin" ]; then
    curl -fsSL "${BASE_URL}/${TRAY_ASSET}" -o "${TMP}/tenrein-tray" 2>/dev/null || true
  fi
fi

mkdir -p "$INSTALL_DIR"
chmod 0755 "${TMP}/tenrein"
mv "${TMP}/tenrein" "${INSTALL_DIR}/tenrein"
ln -sf "${INSTALL_DIR}/tenrein" "${INSTALL_DIR}/trn"
if [ -f "${TMP}/tenrein-tray" ]; then
  chmod 0755 "${TMP}/tenrein-tray"
  mv "${TMP}/tenrein-tray" "${INSTALL_DIR}/tenrein-tray"
fi
if [ -f "${TMP}/tenrein-gui-helper" ]; then
  chmod 0755 "${TMP}/tenrein-gui-helper"
  mv "${TMP}/tenrein-gui-helper" "${INSTALL_DIR}/tenrein-gui-helper"
  echo "Installed tenrein, trn, and companion helpers to ${INSTALL_DIR}"
else
  echo "Installed tenrein and trn to ${INSTALL_DIR}"
fi

export PATH="${INSTALL_DIR}:${PATH}"

if [ "$RUN_SETUP" = "1" ]; then
  echo ""
  echo "Running zero-config auto-setup (detecting harnesses, installing shims/hooks/service)..."
  # shellcheck disable=SC2086
  "${INSTALL_DIR}/tenrein" setup --yes $SETUP_FLAGS || true
fi
