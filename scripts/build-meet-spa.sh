#!/bin/sh
# Build the meet SPA in the pinned yoke sibling. Diagnostics go to stderr
# so callers can use any stdout directly.
#
# Modes:
#   preload   retain integrity-checked sources and provision Node for a later sealed run.
#   optional  build the SPA and PROMOTE dist -> tracked artifact/ when a
#             toolchain is present; degrade to a no-UI build (exit 0) when it is
#             not. The default; used by the ordinary `make build`.
#   required  same promotion, but a missing toolchain is a hard failure — the
#             release path, where a no-UI binary must never ship.
#   check     NON-MUTATING freshness gate. Build a fresh dist and compare it
#             byte-for-byte / file-set against the TRACKED artifact/, WITHOUT
#             touching artifact/. Exit non-zero with an actionable diagnostic
#             when they disagree (a source change shipped without a SPA rebuild)
#             or when the toolchain is missing (fail closed — an unbuildable
#             check proves nothing, so it must not pass). This is the gate that
#             catches a stale tracked bundle; `make test` runs it before any
#             recipe that could silently repair the artifact.
#   compare DIST ARTIFACT
#             the pure comparison primitive underneath `check`: diff two trees
#             and report, with no build, no toolchain and no mutation. Exposed
#             so the freshness gate can be regression-tested without a real
#             SPA build.
set -eu

mode=${1:-optional}
if [ "${BASHY_OFFLINE:-0}" = 1 ] || [ "${MEET_SPA_OFFLINE:-0}" = 1 ]; then
 export BASHY_OFFLINE=1 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
fi
meet_go() {
 if [ -n "${BASHY_BIN:-}" ]; then
  "$BASHY_BIN" go "$@"
 else
  go "$@"
 fi
}

# Overridable ONLY for the hermetic regression test; the default is the pinned
# sibling and is what every real build uses.
web_dir=${MEET_SPA_WEB_DIR:-../yoke/pkg/meet/web}
artifact_dir=
scratch=

cleanup() {
	[ -z "$scratch" ] || rm -rf "$scratch"
}
trap cleanup EXIT HUP INT TERM

# compare_trees FRESH_DIST TRACKED_ARTIFACT
# Read-only. Return 0 when the tracked artifact is byte-for-byte and file-set
# identical to a fresh dist, non-zero otherwise. Never writes to either tree.
compare_trees() {
	fresh=$1
	tracked=$2
	if [ ! -d "$fresh" ]; then
		echo "meet SPA freshness: fresh dist dir missing: $fresh" >&2
		return 1
	fi
	if [ ! -d "$tracked" ]; then
		echo "meet SPA freshness: tracked artifact dir missing: $tracked" >&2
		return 1
	fi
	# diff -r reports BOTH divergences a stale bundle can have: "Only in ..."
	# for a file-set mismatch and "Files ... differ" for a byte mismatch. -q
	# keeps the report to one actionable line per file.
	if diff_out=$(diff -rq "$fresh" "$tracked" 2>&1); then
		echo "meet SPA freshness: tracked artifact matches a fresh build" >&2
		return 0
	fi
	echo "meet SPA freshness: STALE — the tracked artifact disagrees with a fresh SPA build:" >&2
	printf '%s\n' "$diff_out" | sed 's/^/meet SPA freshness:   /' >&2
	echo "meet SPA freshness: rebuild and commit the bundle, then re-run:" >&2
	echo "meet SPA freshness:   scripts/build-meet-spa.sh required   # rebuilds and promotes dist -> artifact" >&2
	echo "meet SPA freshness:   git -C ../yoke add pkg/meet/artifact && commit it" >&2
	return 1
}

# Pure primitive: compare two given trees and stop.
if [ "$mode" = compare ]; then
	if [ "$#" -ne 3 ]; then
		echo "usage: $0 compare DIST_DIR ARTIFACT_DIR" >&2
		exit 2
	fi
	compare_trees "$2" "$3"
	exit $?
fi

case "$mode" in
	optional|required|check|preload) ;;
	*)
		echo "usage: $0 [optional|required|check|preload] | $0 compare DIST ARTIFACT" >&2
		exit 2
		;;
esac

if [ ! -f "$web_dir/package.json" ] || [ ! -f "$web_dir/pnpm-lock.yaml" ]; then
	# The umbrella deliberately supplies ../yoke through go.work. A standalone
	# clone deliberately does not: its yoke is the version pinned in go.mod.
	# The check must still build that exact source tree, but the Go module cache
	# is read-only, so build in a disposable copy and compare it to the pinned
	# module's tracked artifact.
	if [ -z "${MEET_SPA_WEB_DIR:-}" ] && { [ "$mode" = check ] || [ "$mode" = preload ]; }; then
		if yoke_json=$(GOWORK=off meet_go mod download -json github.com/qiangli/yoke 2>&1); then
			yoke_dir=$(printf '%s\n' "$yoke_json" | awk -F '"' '/"Dir"/ { print $4; exit }')
		else
			echo "meet SPA: could not download the yoke module pinned in go.mod:" >&2
			printf '%s\n' "$yoke_json" >&2
			exit 1
		fi
		pinned_web_dir=$yoke_dir/pkg/meet/web
		if [ -f "$pinned_web_dir/package.json" ] && [ -f "$pinned_web_dir/pnpm-lock.yaml" ]; then
			scratch=$(mktemp -d "${TMPDIR:-/tmp}/bashy-meet-spa.XXXXXX")
			cp -R "$pinned_web_dir" "$scratch/web"
			# Go extracts modules read-only. The copied SPA needs to write dist/ and
			# temporary files, while the pinned cache must remain unchanged.
			chmod -R u+w "$scratch/web"
			web_dir=$scratch/web
			artifact_dir=$yoke_dir/pkg/meet/artifact
			echo "meet SPA: using pinned yoke module at $yoke_dir" >&2
		fi
	fi

	if [ ! -f "$web_dir/package.json" ] || [ ! -f "$web_dir/pnpm-lock.yaml" ]; then
	# A standalone clone has no yoke source tree: the binary embeds the SPA
	# artifact committed at the yoke version go.mod pins, which the
	# meet-spa-fresh CI gate keeps fresh. Nothing to rebuild here.
	if [ "$mode" = optional ]; then
		echo "meet SPA: no $web_dir source tree; using the artifact committed at the pinned yoke" >&2
		exit 0
	fi
	echo "meet SPA: missing $web_dir package.json or pnpm-lock.yaml" >&2
	exit 1
	fi
fi

# Content-fingerprint helper over a directory tree, skipping build outputs and
# node_modules. Avoids `find -exec` so it runs identically under bashy and GNU find.
spa_tree_fingerprint() {
	(
		cd "$1" && find . \
			\( -path './node_modules' -o -path './node_modules/*' -o -path './dist' -o -path './dist/*' \) -prune -o \
			-type f -print | LC_ALL=C sort | while IFS= read -r f; do
			printf '%s:' "$f"
			cksum "$f"
		done
	) | cksum | awk '{print $1 "-" $2}'
}

if [ -z "$artifact_dir" ]; then
	artifact_dir=$(cd "$web_dir/.." && pwd)/artifact
fi
stamp_file=$web_dir/dist/.bashy-spa-fresh.stamp

# In optional mode, skip the locked TypeScript + Vite build when the tracked artifact is
# already present, valid, and matches the last content-verified (web, artifact)
# fingerprint. `required` and `check` modes always build fresh unconditionally.
if [ "$mode" = optional ] && [ -s "$artifact_dir/index.html" ] &&
	grep -Eiq '<(html|head)([[:space:]>])' "$artifact_dir/index.html" &&
	[ -f "$stamp_file" ]; then
	cur_stamp="$(spa_tree_fingerprint "$web_dir"):$(spa_tree_fingerprint "$artifact_dir")"
	prev_stamp=$(cat "$stamp_file" 2>/dev/null || true)
	if [ "$cur_stamp" = "$prev_stamp" ]; then
		echo "meet SPA: artifact is content-fresh; skipping optional rebuild" >&2
		exit 0
	fi
fi

# Go reads the exact lock graph and verifies SHA-512 for each source
# archive. Only preload has a network path. No install scripts run.
cache=${MEET_SPA_CACHE:-${BASHY_ARTIFACTS_DIR:-${BASHY_HOME:-$HOME/.bashy}/artifacts}/meet-spa}
if [ -z "${BASHY_BIN:-}" ] && ! { command -v node >/dev/null 2>&1 && command -v go >/dev/null 2>&1; }; then
 for candidate in bin/bashy bin/bashy.exe "$(command -v bashy || true)"; do
  if [ -x "$candidate" ]; then BASHY_BIN=$candidate; break; fi
 done
fi
if [ -n "${BASHY_BIN:-}" ]; then
 case "$BASHY_BIN" in /*) ;; *) BASHY_BIN=$(pwd)/$BASHY_BIN ;; esac
 export BASHY_BIN
 echo "meet SPA: using bashy-provisioned Node" >&2
elif ! { command -v node >/dev/null 2>&1 && command -v go >/dev/null 2>&1; }; then
 echo "meet SPA: $mode requires Bashy or Go and Node" >&2
 [ "$mode" = optional ] && exit 0
 exit 1
fi

if [ "${BASHY_OFFLINE:-0}" = 1 ] || [ "${MEET_SPA_OFFLINE:-0}" = 1 ]; then
 if [ "$mode" = preload ]; then echo "meet SPA: preload requires online mode" >&2; exit 1; fi
else
 if [ -n "${BASHY_BIN:-}" ]; then "$BASHY_BIN" node --version >&2; fi
 GOWORK=off meet_go run ./tools/meetspa -web "$web_dir" -cache "$cache" -preload >&2
 [ "$mode" != preload ] || exit 0
fi

GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local BASHY_OFFLINE=1 meet_go run ./tools/meetspa -web "$web_dir" -cache "$cache" >&2

if [ ! -s "$web_dir/dist/index.html" ] ||
	! grep -Eiq '<(html|head)([[:space:]>])' "$web_dir/dist/index.html"; then
	echo "meet SPA: build completed without a usable dist/index.html" >&2
	exit 1
fi

if [ -z "$artifact_dir" ]; then
	artifact_dir=$(cd "$web_dir/.." && pwd)/artifact
fi

if [ "$mode" = check ]; then
	# NON-MUTATING gate: compare the fresh dist against the tracked artifact and
	# report. Do NOT promote — a check that silently repaired the artifact would
	# hide the very drift it exists to surface (and this runs from `make test`,
	# where a mutation would rewrite someone's tree from under them).
	echo "meet SPA: freshness check — comparing fresh $web_dir/dist against tracked $artifact_dir (no promotion)" >&2
	compare_trees "$web_dir/dist" "$artifact_dir"
	exit $?
fi

# Promote the freshly built bundle into the TRACKED artifact directory that
# pkg/meet embeds. dist/ is the SPA's own scratch and stays ignored; artifact/
# is "these bytes ship", and moving them is a deliberate step that shows up in a
# diff rather than a side effect of whoever last ran vite.
rm -rf "$artifact_dir"
mkdir -p "$artifact_dir"
cp -R "$web_dir/dist/." "$artifact_dir/"
printf '%s\n' "$(spa_tree_fingerprint "$web_dir"):$(spa_tree_fingerprint "$artifact_dir")" >"$stamp_file"
echo "meet SPA: promoted $web_dir/dist -> $artifact_dir" >&2
