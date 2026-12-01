#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

DIST="$ROOT/dist/android"
rm -rf "$DIST"
mkdir -p "$DIST"

ANDROID_DIR="$ROOT/android"

echo "== Building Sarv VPN core from cli/ =="
NULLDPI_SRC="$ROOT/cli" bash "$ANDROID_DIR/tools/nulldpi/build-android.sh"

echo "== Building Android release APKs =="
cd "$ANDROID_DIR"
./gradlew assembleRelease

echo "== Collecting APKs =="
cp app/build/outputs/apk/release/*.apk "$DIST/"

echo
echo "Android artifacts:"
ls -lh "$DIST"
