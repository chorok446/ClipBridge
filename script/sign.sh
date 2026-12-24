#!/usr/bin/env bash
# Checks the APK certificate and signs dist/SHA256SUMS.txt for the desktop updaters.
set -euo pipefail
source "$(dirname "$0")/go-env.sh"
sdk="${ANDROID_HOME:-$ROOT/.tooling/sdk}/build-tools/36.0.0"
[[ -d "$sdk" ]] || sdk="$ROOT/.tooling/tools/android-16"
certificate=8d220f4293192f47bd421cc0b7d2b1648392d58d42b21799f2dacc698637c0d2
java -jar "$sdk/lib/apksigner.jar" verify --print-certs dist/ClipBridge.apk | grep -q "certificate SHA-256 digest: $certificate" ||
  { echo '기존 설치본을 업데이트할 수 없는 Android 서명입니다.'; exit 1; }
(cd dist && shasum -a 256 -c --quiet SHA256SUMS.txt)
go run ./script/sign "$1" dist/SHA256SUMS.txt
