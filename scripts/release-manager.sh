#!/usr/bin/env bash
# Manager-side transport and release mutations. All ssh destinations are roles.
set -euo pipefail
: "${TAG:?set TAG to the candidate vX.Y.Z[-rc.N]-dev}"
[[ $TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$ ]] || { echo "invalid candidate TAG" >&2; exit 2; }
base=${TAG%-dev}
candidate() {
  git fetch --no-tags origin "refs/tags/$TAG:refs/tags/$TAG" >&2 || return
  git rev-parse --verify "refs/tags/$TAG^{commit}"
}
case $1 in
dist)
  : "${BASHY_RELEASE_GATE_HOST:?set BASHY_RELEASE_GATE_HOST to the gate SSH target}"
  : "${COMMIT:?set COMMIT to the full candidate SHA}"
  [[ $COMMIT =~ ^[0-9a-f]{40}$ ]] || { echo 'COMMIT must be a full SHA' >&2; exit 2; }
  # The remote prefix is trusted operator configuration (for example a WSL launcher).
  module=$(awk '$1=="module" {print $2;exit}' go.mod)
  [[ $module =~ ^github\.com/[a-zA-Z0-9._-]+/bashy$ ]]
  ssh -- "$BASHY_RELEASE_GATE_HOST" "${BASHY_RELEASE_GATE_PREFIX:-} bashy -s -- $TAG $COMMIT $module" < scripts/release-dist-remote.sh
  ;;
publish)
  : "${COMMIT:?set COMMIT to the reviewed full SHA}" "${DIST:?set DIST to the reviewed dist directory}" "${RECEIPT:?set RECEIPT to the reviewed evidence.json}"
  [[ $COMMIT =~ ^[0-9a-f]{40}$ ]]
  scripts/verify-release-asset-set.sh "$DIST/assets"
  scripts/go-tool.sh release evidence verify "$RECEIPT" --commit "$COMMIT" --dist "$DIST/assets"
  : "${NOTES:?set NOTES to the reviewed candidate notes including the signing status line}"
  python3 scripts/release-signing-status.py read-note "$NOTES" darwin
  python3 scripts/release-signing-status.py read-note "$NOTES" windows
  notes=refs/notes/bashy-local-gates
  if git notes --ref="$notes" show "$COMMIT" > /dev/null 2>&1; then
    git notes --ref="$notes" show "$COMMIT" | cmp - "$RECEIPT"
  else
    git notes --ref="$notes" add -F "$RECEIPT" "$COMMIT"
  fi
  evidence=$(git rev-parse "$notes")
  git push --atomic origin "$evidence:$notes" "$COMMIT:refs/tags/$TAG"
  gh release create "$TAG" --verify-tag --draft --prerelease --target "$COMMIT" --title "$TAG" --notes-file "$NOTES" "$DIST"/assets/*
  gh workflow run release.yml --ref "$TAG" -f "evidence_commit=$evidence"
  ;;
qa)
  : "${BASHY_QA_LINUX:?set BASHY_QA_LINUX to the Linux SSH target}" "${BASHY_QA_MACOS:?set BASHY_QA_MACOS to the macOS SSH target}" "${BASHY_QA_WINDOWS:?set BASHY_QA_WINDOWS to the Windows SSH target}"
  commit=$(candidate)
  ssh -- "$BASHY_QA_LINUX" "bash -s -- linux $TAG $commit" < scripts/release-qa-unix.sh &
  linux=$!
  ssh -- "$BASHY_QA_MACOS" "bash -s -- darwin $TAG $commit" < scripts/release-qa-unix.sh &
  mac=$!
  # EncodedCommand keeps the script intact through either Windows SSH default shell.
  windows=$( { printf "\$tag = '%s'\n\$commit = '%s'\n" "$TAG" "$commit"; cat scripts/release-qa-windows.ps1; } | iconv -f UTF-8 -t UTF-16LE | base64 | tr -d '\r\n')
  status=0
  ssh -- "$BASHY_QA_WINDOWS" powershell.exe -NoProfile -NonInteractive -EncodedCommand "$windows" || status=1
  wait "$linux" || status=1
  wait "$mac" || status=1
  (( status == 0 )) || exit 1
  for os in linux darwin windows; do
    printf 'update refs/qa/%s/%s %s\n' "$base" "$os" "$commit"
  done | git update-ref --stdin
  ;;
promote)
  : "${TIER_VERDICT:?set TIER_VERDICT to a commit-pinned HTTPS verdict URL}"
  [[ $TIER_VERDICT =~ ^https://[^?#[:space:]]+/[0-9a-f]{40}/[^?#[:space:]]+$ ]] || { echo 'TIER_VERDICT requires a full commit in the URL path' >&2; exit 2; }
  commit=$(candidate)
  verdict=$(mktemp)
  trap 'rm -f "$verdict"' EXIT
  curl -fsSL "$TIER_VERDICT" -o "$verdict"
  scripts/go-tool.sh releaseeligibility --tier-verdict "$verdict" --commit "$commit"
  refs=()
  for os in linux darwin windows; do
    ref=refs/qa/$base/$os
    [[ $(git rev-parse --verify "$ref") == "$commit" ]] || { echo "run release-qa: missing or stale $ref" >&2; exit 1; }
    refs+=("$commit:$ref")
  done
  # A stable tag push itself triggers promote.yml and consumes the repo variable.
  if [[ $base != *-rc.* ]]; then
    [[ $(gh variable get TIER_VERDICT) == "$TIER_VERDICT" ]] || { echo 'set repository variable TIER_VERDICT to the reviewed URL' >&2; exit 1; }
  fi
  git push --atomic origin "${refs[@]}" "$commit:refs/tags/$base"
  if [[ $base == *-rc.* ]]; then
    gh workflow run promote.yml --ref "$base" -f "version=$base" -f 'required_os=linux darwin windows' -f "tier_verdict=$TIER_VERDICT"
  fi
  ;;
*) exit 2 ;;
esac
