#!/bin/sh
set -eu

mode=$1
bin=$2
here=$(pwd -P)
contract=$here/CONTRACT.md
scratch=$(mktemp -d /tmp/shapeware-release-pins.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT

# conform's children get no agent session and no configuration overrides from
# this process. The Go toolchain and its caches are the venue's: the cited go
# test compiles, and a fresh HOME must download nothing.
gobin=$(dirname "$(command -v go)")
run_bashy() {
    env -i PATH="$bin:$gobin:$PATH" HOME="$scratch" TMPDIR="$scratch" \
        USER=tester LOGNAME=tester BASHY_HINTS=off \
        GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)" \
        GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none GOSUMDB=off GOVCS=*:off \
        "$bin/bashy" "$@"
}

case "$mode" in
    test)
        run_bashy conform run "$contract" --path "$bin" --dir "$scratch" --fresh-home
        ;;
    cert)
        reference="\"$bin/session\""
        report=evidence/release-pins-cert.json
        mkdir -p evidence
        run_bashy conform cert --contract "$contract" --reference-cmd "$reference" \
            --candidate-cmd "${3:-$reference}" --bin session --runs 3 \
            --dir "$scratch" --fresh-home --out "$report"
        if ! python3 -c 'import json, sys; sys.exit(json.load(open(sys.argv[1]))["baseline"]["noisy"] != [])' "$report"; then
            printf '%s\n' "Noisy reference assertions. See $report." >&2
            exit 1
        fi
        ;;
    mutate)
        mkdir -p evidence
        result=0
        run_bashy conform mutate "$contract" --path "$bin" --dir "$scratch" --fresh-home \
            > evidence/release-pins-mutate.log 2>&1 || result=$?
        cat evidence/release-pins-mutate.log
        exit "$result"
        ;;
    *)
        printf 'unknown release-pins judge mode: %s\n' "$mode" >&2
        exit 2
        ;;
esac
