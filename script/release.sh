#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tag="${1:-}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '사용법: script/release.sh v0.4.0'; exit 2; }
[[ "$tag" == "v$(tr -d '[:space:]' < core/VERSION)" ]] || { echo 'core/VERSION과 태그가 다릅니다.'; exit 1; }
[[ "$(git branch --show-current)" == main && -z "$(git status --porcelain)" ]] || { echo '먼저 main에 변경 사항을 병합하세요.'; exit 1; }
sha="$(git rev-parse HEAD)"
[[ "$sha" == "$(git ls-remote origin refs/heads/main | cut -f1)" ]] || { echo '원격 main과 로컬 main을 일치시키세요.'; exit 1; }
[[ -f .tooling/android-dev.jks ]] || { echo '기존 Android 서명 키가 필요합니다.'; exit 1; }
./script/android.sh
gh release create "$tag" dist/ClipBridge.apk --draft --target "$sha" --title "ClipBridge $tag" --generate-notes
git tag -a "$tag" -m "ClipBridge $tag"
git push origin "refs/tags/$tag"
