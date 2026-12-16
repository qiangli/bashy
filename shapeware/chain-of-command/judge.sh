#!/bin/sh
set -eu

mode=$1
bin=$2
here=$(pwd -P)
contract=$here/CONTRACT.md
scratch=$(mktemp -d /tmp/shapeware-chain-of-command.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT
cp -R examples "$scratch/"

# Clean caller state for each run. Preserve only the venue toolchain
# and caches, and isolate all role and sprint data from the host.
gobin=$(dirname "$(command -v go)")
run_bashy() {
    env -i PATH="$bin:$gobin:$PATH" HOME="$scratch" TMPDIR="$scratch" \
        BASHY_ADAPTERS_ROOT="$(cat "$bin/impl")" BASHY_STEWARD_DIR="$scratch/steward" BASHY_SPRINT_DIR="$scratch/sprints" USER=tester LOGNAME=tester BASHY_HINTS=off \
        GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)" \
        GOTOOLCHAIN=local \
        "$bin/bashy" "$@"
}

case "$mode" in
    test)
        run_bashy conform run "$contract" --timeout 3m --path "$bin" --dir "$scratch" --fresh-home
        ;;
    cert)
        reference="\"$bin/session\""
        report=evidence/chain-of-command-cert.json
        mkdir -p evidence
        run_bashy conform cert --contract "$contract" --reference-cmd "$reference" \
            --candidate-cmd "${3:-$reference}" --bin session --runs 3 \
            --dir "$scratch" --fresh-home --out "$report"
        if ! run_bashy -c 'jq -e ".baseline.noisy == []" "$1" >/dev/null' _ "$report"; then
            printf '%s\n' "Noisy reference assertions. See $report." >&2
            exit 1
        fi
        ;;
    mutate)
        mkdir -p evidence
        result=0
        run_bashy conform mutate "$contract" --path "$bin" --dir "$scratch" --fresh-home \
            > evidence/chain-of-command-mutate.log 2>&1 || result=$?
        cat evidence/chain-of-command-mutate.log
        exit "$result"
        ;;
    *)
        printf 'unknown chain-of-command judge mode: %s\n' "$mode" >&2
        exit 2
        ;;
esac
