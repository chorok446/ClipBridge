#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .build/android/check
javac --release 11 -encoding UTF-8 -d .build/android/check android/src/kr/clipbridge/AutoPolicy.java Tests/AutoPolicyProbe.java
java -cp .build/android/check kr.clipbridge.AutoPolicyProbe
