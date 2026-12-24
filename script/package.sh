#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(tr -d '[:space:]' < core/VERSION)"
cp README.md README.ko.md SECURITY.md LICENSE THIRD_PARTY_NOTICES.txt dist/
cd dist
ditto -c -k --keepParent ClipBridge.app ClipBridge-macOS.zip
shasum -a 256 ClipBridge.apk ClipBridge.exe ClipBridge-macOS.zip > SHA256SUMS.txt
rm -f "ClipBridge-$version.zip"
zip -q -9 "ClipBridge-$version.zip" ClipBridge-macOS.zip ClipBridge.exe ClipBridge.apk README.md README.ko.md SECURITY.md LICENSE THIRD_PARTY_NOTICES.txt SHA256SUMS.txt
unzip -tq "ClipBridge-$version.zip"
unzip -tq ClipBridge-macOS.zip
shasum -a 256 -c SHA256SUMS.txt
