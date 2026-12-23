#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .build
swiftc -D STANDALONE -module-cache-path "$PWD/.tooling/clang" Sources/ClipBridge/Clipboard.swift Tests/ClipBridgeTests/ClipboardTests.swift -o .build/check-board
.build/check-board
