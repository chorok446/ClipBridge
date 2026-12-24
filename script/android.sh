#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
SDK="${ANDROID_HOME:-$PWD/.tooling/sdk}"
BT="${ANDROID_BUILD_TOOLS:-$SDK/build-tools/36.0.0}"
if [[ ! -x "$BT/aapt2" ]]; then BT="$PWD/.tooling/tools/android-16"; fi
API="$SDK/platforms/android-36/android.jar"
[[ -f "$API" ]] || API="$SDK/android-36/android.jar"
KOTLINC="${KOTLIN_HOME:-$PWD/.tooling/kotlinc}/bin/kotlinc"
[[ -x "$KOTLINC" ]] || KOTLINC="$(command -v kotlinc)"
OUT="$PWD/.build/android"
mkdir -p "$OUT" .tooling dist
WORK=$(mktemp -d "$OUT/build.XXXXXX")
"$BT/aapt2" compile --dir android/res -o "$WORK/res.zip"
VERSION="$(tr -d '[:space:]' < core/VERSION)"
IFS=. read -r MAJOR MINOR PATCH <<< "$VERSION"
"$BT/aapt2" link --version-name "$VERSION" --version-code $((MAJOR * 10000 + MINOR * 100 + PATCH)) --manifest android/AndroidManifest.xml -I "$API" -o "$WORK/unsigned.apk" "$WORK/res.zip"
"$KOTLINC" -jvm-target 11 -no-reflect -include-runtime -classpath "$API" \
  -d "$WORK/app.jar" android/src/kr/clipbridge/*.kt
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --min-api 29 --lib "$API" --output "$WORK" "$WORK/app.jar"
mkdir -p "$WORK/assets"
cp LICENSE THIRD_PARTY_NOTICES.txt "$WORK/assets/"
(cd "$WORK" && zip -q unsigned.apk classes*.dex assets/*)
"$BT/zipalign" -f 4 "$WORK/unsigned.apk" "$WORK/aligned.apk"
# Keep the personal development signing key local, separate from distributable files.
umask 077
KEY=.tooling/android-dev.jks
PASS=.tooling/android-dev.password
if [[ ! -f "$KEY" ]]; then
  openssl rand -hex 32 > "$PASS"
  keytool -genkeypair -storepass:file "$PASS" -keypass:file "$PASS" -keystore "$KEY" -alias clipbridge -keyalg RSA -keysize 3072 -dname 'CN=ClipBridge Local' -validity 3650
fi
java -jar "$BT/lib/apksigner.jar" sign --ks "$KEY" --ks-pass "file:$PASS" --out dist/ClipBridge.apk "$WORK/aligned.apk"
chmod 644 dist/ClipBridge.apk
java -jar "$BT/lib/apksigner.jar" verify --verbose dist/ClipBridge.apk
"$BT/aapt2" dump badging dist/ClipBridge.apk | sed -n '1,20p'
