#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

DIST="$ROOT/dist/cli"
rm -rf "$DIST"
mkdir -p "$DIST"

echo "== Building CLI binaries =="
for target in linux/amd64 linux/arm64 windows/amd64 darwin/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  ext=""
  [ "$os" = "windows" ] && ext=".exe"
  out="$DIST/nulldpi-${os}-${arch}${ext}"
  echo "  $target -> $(basename "$out")"
  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w" -o "$out" ./cli
done

echo
echo "CLI artifacts:"
ls -lh "$DIST"
