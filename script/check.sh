#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/go-env.sh"
go vet ./core ./cmd/bridge
GOOS=windows GOARCH=amd64 go vet ./cmd/windows
go test -count=1 -race -v ./core ./cmd/windows
./script/android-check.sh
./script/test-pasteboard.sh
codesign --verify --deep --strict dist/ClipBridge.app
file dist/ClipBridge.exe
