#!/usr/bin/env bash
# Release gate: pinned govulncheck in source mode over the bashy executable's
# release tag sets and the siblings it ships (outpost, yoke), each as its own
# module with GOWORK=off — exactly what a release build resolves.
# govulncheck is BUILT with the release toolchain (the `toolchain` line of
# bashy's go.mod), so the stdlib it judges is the one the
# release links. Same verdict rule as builds/_shared/kinds/go/audit.yml: a
# finding whose first trace frame names a function is REACHABLE and makes this
# checker return nonzero; the release workflow chooses report-only or blocking
# policy. Package- and module-level findings are reported, never waived away.
#
# usage: scripts/govulncheck-release.sh [MODULE_DIR...]   (default: . ../outpost ../yoke)
# env:   GOVULNCHECK_VERSION (default v1.9.0), GOVULNCHECK_OUT (report directory)
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
version=${GOVULNCHECK_VERSION:-v1.9.0}
out=${GOVULNCHECK_OUT:-$root/bin/govulncheck}
want=$(sed -n 's/^toolchain \(go[0-9][0-9.]*\)[[:space:]]*$/\1/p' go.mod | head -n1)
[[ -n $want ]] || { echo "govulncheck-release: go.mod declares no toolchain" >&2; exit 1; }
export GOTOOLCHAIN=$want GOWORK=off
have=$(go env GOVERSION)
[[ $have == "$want" ]] || { echo "govulncheck-release: toolchain $have, release needs $want" >&2; exit 1; }
# bashy alone parses the reports (Sprint 227: no python3).
bashy_bin=${BASHY:-bashy}
command -v "$bashy_bin" >/dev/null || { echo "govulncheck-release: bashy is required (set BASHY to the bashy executable)" >&2; exit 1; }

mkdir -p "$out"
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
scanner=$bin/govulncheck
db_args=()
if [[ ${BASHY_OFFLINE:-0} == 1 ]]; then
  inputs=${root%/*}
  scanner="$inputs/dist-closure/govulncheck"
  [[ -x $scanner && -s "$inputs/vulndb/index/db.json" ]] || { echo 'missing offline scanner or database' >&2; exit 1; }
  go version -m "$scanner" | awk -v v="$version" -v tool="$have" '
    NR == 1 && $NF == tool { correct = 1 }
    $1 == "mod" && $2 == "golang.org/x/vuln" && $3 == v { pinned = 1 }
    END { exit !(correct && pinned) }' || { echo 'incorrect offline scanner version' >&2; exit 1; }
  db_args=(-db "file://$inputs/vulndb")
else
  GOBIN=$bin go install "golang.org/x/vuln/cmd/govulncheck@$version"
fi
echo "govulncheck $version built with $have"

(($#)) || set -- . ../outpost ../yoke
status=0
blocked=0
for dir in "$@"; do
  # Only Yoke declares these sources. Bashy also has a submodule for examples.
  missing=()
  for src in external/ollama/src external/podman/src; do
    [[ -f $dir/$src/go.mod ]] || ! grep -Eqs "^[[:space:]]*path[[:space:]]*=[[:space:]]*$src[[:space:]]*$" "$dir/.gitmodules" || missing+=("$src")
  done
  if ((${#missing[@]})); then
    [[ ${BASHY_OFFLINE:-0} != 1 ]] || { echo "missing offline submodules under $dir: ${missing[*]}" >&2; exit 1; }
    "$bashy_bin" git -C "$dir" submodule update --init "${missing[@]}" </dev/null
  fi
  mod=$(cd "$dir" && go list -m)
  tags_sets=('')
  target=./...
  if [[ $mod == github.com/qiangli/bashy ]]; then
    tags_sets=('' embed_runner bashy_engines)
    target=./cmd/bashy
  fi
  for tags in "${tags_sets[@]}"; do
  name=$(basename "$mod")${tags:+.$tags}
  report=$out/$name.govulncheck.json
  # Scan what ships: release binaries are pure Go (CGO_ENABLED=0), and with
  # cgo off podman's image library needs its pure-Go OpenPGP mechanism
  # (containers_image_openpgp) instead of gpgme's C headers, which the
  # bashy-based build image does not carry (no package manager, Sprint 227).
  tag_args=(-tags "containers_image_openpgp${tags:+,$tags}")
  # govulncheck exits 3 when it finds anything; the verdict is rendered below.
  scan_status=0
  (cd "$dir" && CGO_ENABLED=0 "$scanner" ${db_args[@]+"${db_args[@]}"} -format json ${tag_args[@]+"${tag_args[@]}"} "$target") >"$report" || scan_status=$?
  # Exit 3 carries findings; every other nonzero exit is a scanner failure,
  # even when it emitted a config header before failing to load packages.
  if ((scan_status != 0 && scan_status != 3)); then
    echo "$mod: govulncheck failed (exit $scan_status, report: $report)" >&2
    status=1
    continue
  fi
  # One line per OSV at its most precise level: REACHABLE (a called symbol),
  # package (imported, vulnerable code not called) or module (required only).
  # A stream without a govulncheck config object is no report: jq fails.
  "$bashy_bin" jq -rs '(map(select(has("config"))) | length) as $c
    | if $c == 0 then error("no govulncheck config in the report") else
      [ .[] | select(.finding) | .finding | ((.trace // [{}])[0]) as $t
        | {osv: .osv, level: (if $t.function then 3 elif $t.package then 2 else 1 end), mod: ($t.module // "")} ]
      | group_by(.osv) | map(sort_by(-.level) | .[0]) | .[]
      | "\(["", "module", "package", "REACHABLE"][.level])\t\(.osv)\t\(.mod)"
      end' "$report" </dev/null >"$bin/found" ||
    { echo "$mod: govulncheck produced no report ($report)" >&2; status=1; continue; }
  sort -o "$bin/found" "$bin/found"
  reachable=$(grep -c '^REACHABLE' "$bin/found" || true)
  pkg=$(grep -c '^package' "$bin/found" || true)
  modonly=$(grep -c '^module' "$bin/found" || true)
  echo "$mod${tags:+ [$tags]}: $reachable reachable, $pkg package-level, $modonly module-only (report: $report)"
  sed 's/^/  /' "$bin/found"
  if [[ $mod == github.com/qiangli/bashy && $tags == bashy_engines ]]; then
    awk '$1 == "REACHABLE" { print $2 }' "$bin/found" >"$bin/reachable"
    awk '!/^([[:space:]]*#|[[:space:]]*$)/ { print $1 }' vuln-ignore | sort -u >"$bin/waived"
    unwaived=$(comm -23 "$bin/reachable" "$bin/waived" | tee "$bin/unwaived" | wc -l | tr -d ' ')
    echo "  $unwaived unwaived reachable"
    sed 's/^/    /' "$bin/unwaived"
    ((unwaived == 0)) || blocked=1
  else
    ((reachable == 0)) || blocked=1
  fi
  done
done
if ((blocked)); then
  status=1
  echo "govulncheck-release: reachable vulnerabilities found" >&2
fi
exit "$status"
