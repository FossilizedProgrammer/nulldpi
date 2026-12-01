#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

./build-cli.sh
./build-desktop.sh
./build-android.sh

echo
echo "All release artifacts are under dist/"
