#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/go-env.sh"
app="$ROOT/dist/ClipBridge.app"
contents="$app/Contents"
if [[ "${1:-run}" != "--build-only" ]]; then
  pkill -f "^$app/Contents/MacOS/ClipBridge([[:space:]]|$)" >/dev/null 2>&1 || true
fi
version="$(tr -d '[:space:]' < core/VERSION)"
mkdir -p "$contents"/{MacOS,Helpers,Resources}
cp LICENSE THIRD_PARTY_NOTICES.txt Sources/AppIcon.icns "$contents/Resources/"
go build -trimpath -o "$contents/Helpers/clipbridge-core" ./cmd/bridge
export CLANG_MODULE_CACHE_PATH="$ROOT/.tooling/clang"
swift build -c release --product ClipBridge
cp "$(swift build -c release --show-bin-path)/ClipBridge" "$contents/MacOS/"
strip -S -x "$contents/MacOS/ClipBridge" # Debug records contain local folder names.
cat > "$contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>ClipBridge</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>CFBundleIdentifier</key><string>kr.clipbridge.desktop</string>
<key>CFBundleName</key><string>ClipBridge</string>
<key>CFBundleDevelopmentRegion</key><string>en</string>
<key>CFBundleLocalizations</key><array><string>en</string><string>ko</string></array>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$version</string>
<key>CFBundleVersion</key><string>$version</string>
<key>LSMinimumSystemVersion</key><string>14.0</string>
<key>LSUIElement</key><true/>
<key>NSPrincipalClass</key><string>NSApplication</string>
<key>NSLocalNetworkUsageDescription</key><string>연결한 기기 사이에 텍스트, 이미지와 파일을 전달합니다.</string>
</dict></plist>
PLIST
codesign --force --sign - "$contents/Helpers/clipbridge-core"
codesign --force --sign - "$app"
case "${1:-run}" in
  --build-only) exit 0;;
  run|--verify) /usr/bin/open -n "$app";;
  *) echo "usage: $0 [--build-only|--verify]"; exit 2;;
esac
if [[ "${1:-run}" == "--verify" ]]; then sleep 2; pgrep -x ClipBridge; fi
