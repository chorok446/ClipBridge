#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
cp README.md dist/README.md
cd dist
ditto -c -k --keepParent ClipBridge.app ClipBridge-macOS.zip
shasum -a 256 ClipBridge.apk ClipBridge.exe ClipBridge-macOS.zip > SHA256SUMS.txt
zip -q -9 ClipBridge-0.3.zip ClipBridge-macOS.zip ClipBridge.exe ClipBridge.apk README.md SHA256SUMS.txt
unzip -tq ClipBridge-0.3.zip
unzip -tq ClipBridge-macOS.zip
shasum -a 256 -c SHA256SUMS.txt
