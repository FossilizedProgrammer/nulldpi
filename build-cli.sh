#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

DIST="$ROOT/dist/cli"
rm -rf "$DIST"
mkdir -p "$DIST"

echo "== Building CLI binaries (linux) =="
for arch in amd64 arm64; do
  out="$DIST/nulldpi-linux-${arch}"
  echo "  linux/$arch -> $(basename "$out")"
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w" -o "$out" ./cli
done

echo
echo "CLI artifacts:"
ls -lh "$DIST"
