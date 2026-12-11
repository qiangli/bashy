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
command -v python3 >/dev/null || { echo "govulncheck-release: python3 is required" >&2; exit 1; }

mkdir -p "$out"
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
GOBIN=$bin go install "golang.org/x/vuln/cmd/govulncheck@$version"
echo "govulncheck $version built with $have"

(($#)) || set -- . ../outpost ../yoke
status=0
blocked=0
for dir in "$@"; do
  if [[ -f $dir/.gitmodules && ( ! -f $dir/external/ollama/src/go.mod || ! -f $dir/external/podman/src/go.mod ) ]]; then
    git -C "$dir" submodule update --init external/ollama/src external/podman/src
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
  tag_args=()
  [[ -z $tags ]] || tag_args=(-tags "$tags")
  # govulncheck exits 3 when it finds anything; the verdict is rendered below.
  scan_status=0
  (cd "$dir" && "$bin/govulncheck" -format json ${tag_args[@]+"${tag_args[@]}"} "$target") >"$report" || scan_status=$?
  # Exit 3 carries findings; every other nonzero exit is a scanner failure,
  # even when it emitted a config header before failing to load packages.
  if ((scan_status != 0 && scan_status != 3)); then
    echo "$mod: govulncheck failed (exit $scan_status, report: $report)" >&2
    status=1
    continue
  fi
  # One line per OSV at its most precise level: REACHABLE (a called symbol),
  # package (imported, vulnerable code not called) or module (required only).
  # Exit 2 means the stream carries no govulncheck config, i.e. no report.
  python3 - "$report" >"$bin/found" <<'PY' ||
import json, sys
dec, text, pos, best, config = json.JSONDecoder(), open(sys.argv[1]).read(), 0, {}, False
while True:
    while pos < len(text) and text[pos].isspace():
        pos += 1
    if pos == len(text):
        break
    msg, pos = dec.raw_decode(text, pos)
    config = config or "config" in msg
    f = msg.get("finding")
    if f:
        top = (f.get("trace") or [{}])[0]
        level = 3 if top.get("package") and top.get("function") else 3 if top.get("function") else 2 if top.get("package") else 1
        if level > best.get(f["osv"], (0, ""))[0]:
            best[f["osv"]] = (level, top.get("module", ""))
if not config:
    sys.exit(2)
for osv, (level, mod) in sorted(best.items()):
    print(f"{['', 'module', 'package', 'REACHABLE'][level]}\t{osv}\t{mod}")
PY
    { echo "$mod: govulncheck produced no report ($report)" >&2; status=1; continue; }
  sort -o "$bin/found" "$bin/found"
  reachable=$(grep -c '^REACHABLE' "$bin/found" || true)
  pkg=$(grep -c '^package' "$bin/found" || true)
  modonly=$(grep -c '^module' "$bin/found" || true)
  echo "$mod${tags:+ [$tags]}: $reachable reachable, $pkg package-level, $modonly module-only (report: $report)"
  sed 's/^/  /' "$bin/found"
  # rc.51 (owner decision 2026-12-10): the exact OSV ids in vuln-ignore are
  # waived for every scanned module and tag set, not only bashy_engines, so
  # the advisories published after rc.50 can be waived in outpost and yoke as
  # well. Any other reachable id still blocks. rc.52 empties vuln-ignore.
  awk '$1 == "REACHABLE" { print $2 }' "$bin/found" | sort -u >"$bin/reachable"
  awk '!/^([[:space:]]*#|[[:space:]]*$)/ { print $1 }' "$root/vuln-ignore" | sort -u >"$bin/waived"
  unwaived=$(comm -23 "$bin/reachable" "$bin/waived" | tee "$bin/unwaived" | wc -l | tr -d ' ')
  echo "  $unwaived unwaived reachable"
  sed 's/^/    /' "$bin/unwaived"
  ((unwaived == 0)) || blocked=1
  done
done
if ((blocked)); then
  status=1
  echo "govulncheck-release: reachable vulnerabilities found" >&2
fi
exit "$status"
