#!/usr/bin/env bash
# Builds, signs and publishes a release on the Mac that holds both signing keys.
# GitHub only runs the checks: it must not be able to produce an update on its own.
set -euo pipefail
cd "$(dirname "$0")/.."
root="$PWD"
tag="${1:-}"
notes="${2:-}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '사용법: script/release.sh v0.4.2 [릴리스 노트.md]'; exit 2; }
[[ -z "$notes" || -f "$notes" ]] || { echo '릴리스 노트 파일이 없습니다.'; exit 2; }
[[ "$tag" == "v$(tr -d '[:space:]' < core/VERSION)" ]] || { echo 'core/VERSION과 태그가 다릅니다.'; exit 1; }
[[ "$(git branch --show-current)" == main && -z "$(git status --porcelain)" ]] || { echo '먼저 main에 변경 사항을 병합하세요.'; exit 1; }
sha="$(git rev-parse HEAD)"
[[ "$sha" == "$(git ls-remote origin refs/heads/main | cut -f1)" ]] || { echo '원격 main과 로컬 main을 일치시키세요.'; exit 1; }
for key in android-dev.jks android-dev.password update-signing.key; do
  [[ -f ".tooling/$key" ]] || { echo "서명 키가 필요합니다: .tooling/$key"; exit 1; }
done
checks="$(gh run list --workflow ci.yml --commit "$sha" --event push --json conclusion --jq '.[0].conclusion')"
[[ "$checks" == success ]] || { echo "main 검사가 통과해야 합니다. 현재 상태: ${checks:-없음}"; exit 1; }

# A fresh checkout: nothing left over in dist or the working folder can slip in.
work="$(mktemp -d)"
trap 'git worktree remove --force "$work/src" 2>/dev/null || true; rm -rf "$work"' EXIT
git worktree add --quiet --detach "$work/src" "$sha"
ln -s "$root/.tooling" "$work/src/.tooling"
cd "$work/src"
./script/build_and_run.sh --build-only
./script/windows.sh
./script/android.sh
./script/package.sh
./script/sign.sh "$tag"

cd dist
if strings -a ClipBridge.exe ClipBridge.app/Contents/MacOS/ClipBridge ClipBridge.app/Contents/Helpers/clipbridge-core | grep -q "$HOME"; then
  echo '빌드에 이 Mac의 사용자 폴더 경로가 들어 있습니다.'; exit 1
fi
files=(ClipBridge-macOS.zip ClipBridge.exe ClipBridge.apk SHA256SUMS.txt SHA256SUMS.txt.sig ../LICENSE ../THIRD_PARTY_NOTICES.txt)
text=(--generate-notes)
[[ -z "$notes" ]] || text=(--notes-file "$(cd "$root" && cd "$(dirname "$notes")" && pwd)/$(basename "$notes")")
gh release create "$tag" "${files[@]}" --draft --target "$sha" --title "ClipBridge $tag" "${text[@]}"
git tag -a "$tag" -m "ClipBridge $tag" "$sha"
git push origin "refs/tags/$tag"
# Published releases are immutable, so everything must be attached by now.
gh release edit "$tag" --draft=false --latest
echo "게시했습니다: $tag"
