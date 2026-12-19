#!/usr/bin/env bash
# CI view of the siblings bashy pins in go.mod (no pin file): link ../outpost
# to the pinned outpost module directory (read-only: goreleaser's outpost
# build, the outpost license) and clone ../yoke at the pinned yoke commit
# (writable: the meet SPA freshness check builds inside pkg/meet/web; the
# seed-band check reads it). Exports OUTPOST_COMMIT (the
# full commit, for the fleet webhook) and SHELL_RUNTIME_COMMIT (the sh fork
# version on go.mod's replace line) to $GITHUB_ENV when set, and prints them.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off
# bashy alone: fetch, jq and git are bashy's own (Sprint 227: no curl, no python3).
bashy_bin=${BASHY:-bashy}
command -v "$bashy_bin" >/dev/null || { echo "resolve-pinned-siblings: bashy is required (set BASHY to the bashy executable)" >&2; exit 1; }
# release-dist staged full checkouts before sealing the image. Match their
# clean HEADs to both the candidate manifest and the go.mod pseudo-versions.
if [[ ${BASHY_OFFLINE:-0} == 1 ]]; then
  for role in outpost yoke; do
    version=$(go list -mod=readonly -m -f '{{.Version}}' "github.com/qiangli/$role")
    rev=${version##*-}
    sha=$("$bashy_bin" git -C "../$role" rev-parse HEAD)
    expected=$("$bashy_bin" jq -r ".sources.$role.commit" /work/dist-inputs.json)
    dirty=$("$bashy_bin" git -C "../$role" status --porcelain)
    [[ $rev =~ ^[0-9a-f]{12}$ && $sha == "$rev"* && $sha == "$expected" && -z $dirty ]] ||
      { echo "offline sibling differs from pin: $role" >&2; exit 1; }
  done
  exit 0
fi
info() { GOPROXY=direct GOFLAGS=-mod=mod go mod download -json "$1"; }
# field KEY...: the nested JSON string at KEY.KEY..., or empty.
field() { local path="" k; for k in "$@"; do path="$path.$k"; done; "$bashy_bin" jq -r "$path // \"\""; }
outpost=$(info github.com/qiangli/outpost)
yoke=$(info github.com/qiangli/yoke)
# commit INFO REPO: the full commit a module version names. A cache hit carries
# no Origin, so expand the pseudo-version's revision through the GitHub API.
commit() {
  local c rev auth=()
  c=$(printf '%s' "$1" | field Origin Hash)
  if [[ -z $c ]]; then
    rev=$(printf '%s' "$1" | field Version | sed -n 's/.*-\([0-9a-f]\{12\}\)$/\1/p')
    [[ -n ${GITHUB_TOKEN:-} ]] && auth=(-H "Authorization: Bearer $GITHUB_TOKEN")
    c=$("$bashy_bin" fetch -f "${auth[@]}" "https://api.github.com/repos/$2/commits/$rev" </dev/null | field sha)
  fi
  printf '%s' "$c"
}
outpost_dir=$(printf '%s' "$outpost" | field Dir)
outpost_commit=$(commit "$outpost" qiangli/outpost)
yoke_commit=$(commit "$yoke" qiangli/yoke)
[[ $yoke_commit =~ ^[0-9a-f]{40}$ ]] || { echo "resolve-pinned-siblings: no yoke commit" >&2; exit 1; }
[[ $outpost_commit =~ ^[0-9a-f]{40}$ ]] || { echo "resolve-pinned-siblings: no outpost commit" >&2; exit 1; }
shell_runtime=$(sed -n -E 's|^[[:space:]]*(require[[:space:]]+)?github[.]com/qiangli/bash[[:space:]]+([^[:space:]]+).*|\2|p' go.mod)
[[ -n $shell_runtime ]] || { echo "resolve-pinned-siblings: no Bash module requirement in go.mod" >&2; exit 1; }
if [[ -e ../outpost && ! -L ../outpost ]]; then
  echo "resolve-pinned-siblings: ../outpost exists and is not a link; leaving it" >&2
else
  ln -sfn "$outpost_dir" ../outpost
fi
if [[ -e ../yoke ]]; then
  echo "resolve-pinned-siblings: ../yoke exists; leaving it" >&2
else
  "$bashy_bin" git clone --quiet https://github.com/qiangli/yoke.git ../yoke </dev/null
  "$bashy_bin" git -C ../yoke checkout --quiet "$yoke_commit" </dev/null
fi
if [[ -f ../yoke/.gitmodules && ( ! -f ../yoke/external/ollama/src/go.mod || ! -f ../yoke/external/podman/src/go.mod ) ]]; then
  "$bashy_bin" git -C ../yoke submodule update --init external/ollama/src external/podman/src </dev/null
fi
if [[ -n ${GITHUB_ENV:-} ]]; then
  { echo "OUTPOST_COMMIT=$outpost_commit"; echo "SHELL_RUNTIME_COMMIT=$shell_runtime"; echo "SHELL_RUNTIME_COMMIT_TIME="; } >> "$GITHUB_ENV"
fi
echo "OUTPOST_COMMIT=$outpost_commit"
echo "SHELL_RUNTIME_COMMIT=$shell_runtime"
