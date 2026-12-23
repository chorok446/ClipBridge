#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/go-env.sh"
export CGO_ENABLED=0 GOOS=windows GOARCH=amd64
go build -trimpath -ldflags="-H windowsgui -s -w" -o dist/ClipBridge.exe ./cmd/windows
