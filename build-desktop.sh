#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

DIST="$ROOT/dist/desktop"
rm -rf "$DIST"
mkdir -p "$DIST"

# The desktop app links the whole core (internal/cli), so it needs no separate
# nulldpi binary next to it or inside it. It is a Linux build only; Fyne needs
# cgo, so the host toolchain has to be able to link the GUI libraries.
echo "== Building desktop binary (linux) =="

echo "  linux/amd64"
GOOS=linux GOARCH=amd64 CGO_ENABLED=1 \
  go build -trimpath -ldflags "-s -w" -o "$DIST/nulldpi-desktop-linux-amd64" ./desktop

echo
echo "Desktop artifacts:"
ls -lh "$DIST"
