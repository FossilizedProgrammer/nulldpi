#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

DIST="$ROOT/dist/desktop"
rm -rf "$DIST"
mkdir -p "$DIST"

# The desktop app links the whole core (internal/cli), so it needs no separate
# nulldpi binary next to it or inside it.
echo "== Building desktop binaries =="

echo "  linux/amd64"
GOOS=linux GOARCH=amd64 CGO_ENABLED=1 \
  go build -trimpath -ldflags "-s -w" -o "$DIST/nulldpi-desktop-linux-amd64" ./desktop

if command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then
  echo "  windows/amd64"
  # -H windowsgui makes the binary a GUI-subsystem program: launching it from
  # Explorer (or a shortcut) opens the window alone, with no console window
  # behind it. The "serve" child the app spawns inherits that, so the proxy runs
  # without a console. The CLI binary from ./cli is the one to use in a terminal.
  GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc \
    go build -trimpath -ldflags "-s -w -H windowsgui" -o "$DIST/nulldpi-desktop-windows-amd64.exe" ./desktop
else
  echo "  (skip windows desktop: x86_64-w64-mingw32-gcc not found)"
fi

echo
echo "Desktop artifacts:"
ls -lh "$DIST"
