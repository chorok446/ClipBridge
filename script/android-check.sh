#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
KOTLINC="${KOTLIN_HOME:-$PWD/.tooling/kotlinc}/bin/kotlinc"
[[ -x "$KOTLINC" ]] || KOTLINC="$(command -v kotlinc)"
mkdir -p .build/android/check
"$KOTLINC" -jvm-target 11 -no-reflect -include-runtime \
  android/src/kr/clipbridge/AutoPolicy.kt android/src/kr/clipbridge/Versions.kt Tests/AutoPolicyProbe.kt \
  -d .build/android/check/probe.jar
java -jar .build/android/check/probe.jar
