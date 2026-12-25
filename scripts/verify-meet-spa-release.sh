#!/bin/sh
# GoReleaser post-build hook: start the native artifact and ask its HTTP server
# for the REAL room, failing before GoReleaser reaches its publish phase.
#
# This used to also assert the meetspa build tag. The tag is gone — the room is
# compiled in unconditionally from pkg/meet/artifact — so the only question left
# is the one that always mattered: does the shipped binary actually serve the UI?
# A tracked artifact directory can go stale (a source change with no SPA rebuild
# ships yesterday's bundle), which is exactly the failure a runtime check sees
# and a tag check never could.
set -eu

if [ "$#" -ne 2 ]; then
	echo "usage: $0 BINARY TARGET" >&2
	exit 2
fi

binary=$1
target=$2

# Developer builds on Linux and macOS put the Go program beside a tiny native
# signal-forwarding launcher as BINARY.real; GoReleaser artifacts are direct Go
# executables. Smoke whichever form is actually runnable here.
artifact=$binary
if [ ! -x "$artifact" ] && [ -x "$binary.real" ]; then
	artifact=$binary.real
fi

# A static build of the same version may stand in for a binary this machine
# cannot load (the Linux release binary needs glibc; the bashy-based build
# image has none). Say so: it is the same version and the same meet adapter.
if [ -n "${BASHY_SPA_SMOKE_BINARY:-}" ]; then
	[ -x "$BASHY_SPA_SMOKE_BINARY" ] || { echo "meet SPA release gate: BASHY_SPA_SMOKE_BINARY=$BASHY_SPA_SMOKE_BINARY is not executable" >&2; exit 1; }
	echo "meet SPA release gate: $target smoke runs $BASHY_SPA_SMOKE_BINARY (static build of this release) in place of $binary"
	artifact=$BASHY_SPA_SMOKE_BINARY
fi
# Only the native target can be executed on this machine.
case "$target" in
*"$(go env GOOS)"*"$(go env GOARCH)"*) ;;
*)
	echo "meet SPA release gate: $target is not native here; skipping runtime smoke"
	exit 0
	;;
esac

state_dir=$(mktemp -d "${TMPDIR:-/tmp}/bashy-meet-spa.XXXXXX")
port=${BASHY_MEET_SMOKE_PORT:-18641}
# The server opens its page only to a caller that presents the secret it
# writes when it starts, one file per port under the bashy home. That is what
# the tray and `bashy steward window open` do.
secret_file="${BASHY_HOME:-$HOME/.bashy}/meet/steward-window-$port.secret"
server_pid=

cleanup() {
	if [ -n "$server_pid" ]; then
		kill "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	rm -rf "$state_dir"
}
trap cleanup EXIT HUP INT TERM

# `meet` is a command adapter: its first use may build the yoke/meet binary.
# Warm it before the timed readiness window so the smoke measures the server,
# not a cold adapter build (Sprint 692 release story).
BASHY_MEET_DIR="$state_dir" "$artifact" meet --help >"$state_dir/warm.log" 2>&1 || true
BASHY_MEET_DIR="$state_dir" "$artifact" meet serve --port "$port" >"$state_dir/server.log" 2>&1 &
server_pid=$!

body=$state_dir/index.html
ready=false
i=0
while [ "$i" -lt 150 ]; do
	# bashy's own fetch (Sprint 227: no curl in the build image).
	if [ -r "$secret_file" ] && "${BASHY:-bashy}" fetch -f --timeout 2s -o "$body" -H "X-Bashy-Steward-Token: $(cat "$secret_file")" "http://127.0.0.1:$port/" </dev/null >/dev/null 2>&1; then
		ready=true
		break
	fi
	if ! kill -0 "$server_pid" 2>/dev/null; then
		break
	fi
	i=$((i + 1))
	sleep 0.1
done

if [ "$ready" != true ]; then
	echo "meet SPA release gate: $target server did not become ready" >&2
	cat "$state_dir/server.log" >&2
	exit 1
fi
if grep -Fq 'built without the web room' "$body"; then
	echo "meet SPA release gate: $target served the no-UI fallback" >&2
	exit 1
fi
if ! grep -Eiq '<base[[:space:]][^>]*href="/"' "$body"; then
	echo "meet SPA release gate: $target did not serve an injected <base href=\"/\"> tag" >&2
	exit 1
fi

echo "meet SPA release gate: $target served the embedded UI"
head -c 200 "$body"
printf '\n'
