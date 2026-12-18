#!/bin/sh
set -eu

mode=$1
bin=$2
here=$(pwd -P)
contract=$here/CONTRACT.md
scratch=$(mktemp -d /tmp/shapeware-paid-work.XXXXXXXX)
trap 'rm -rf "$scratch"' EXIT

# The contract's callers are stated by the launcher, never inherited: conform's
# children get no agent session and no configuration overrides from this
# process. The Go toolchain and its caches are the venue's (SKILL.md,
# "Operating the bashy reference"): the mb and inbox adapters compile on first
# use, and a fresh HOME must download nothing.
gobin=$(dirname "$(command -v go)")
run_bashy() {
    env -i PATH="$bin:$gobin:$PATH" HOME="$scratch" TMPDIR="$scratch" \
        USER=tester LOGNAME=tester BASHY_HINTS=off \
        GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)" \
        GOTOOLCHAIN=local \
        "$bin/bashy" "$@"
}

case "$mode" in
    test)
        run_bashy conform run "$contract" --timeout 10m --path "$bin" --dir "$scratch" --fresh-home
        ;;
    cert)
        reference="\"$bin/session\""
        report=evidence/paid-work-cert.json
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
        # Mutants are independent: run SHARDS of them at once (conform numbers
        # shards from 0 and gives shard K every mutant I with I % SHARDS == K), each shard in its
        # own scratch directory with its own fresh HOME, then add the shards up.
        # Serially this contract's 78+ mutants took about 50 minutes.
        mkdir -p evidence
        shards=${MUTATE_SHARDS:-8}
        : > evidence/paid-work-mutate.log
        k=0
        while [ "$k" -lt "$shards" ]; do
            mkdir -p "$scratch/shard$k"
            (run_bashy conform mutate "$contract" --path "$bin" --dir "$scratch/shard$k" --fresh-home \
                --shards "$shards" --shard "$k" > "$scratch/shard$k.log" 2>&1; echo "exit $?" >> "$scratch/shard$k.log") &
            k=$((k + 1))
        done
        wait
        killed=0 total=0 result=0
        k=0
        while [ "$k" -lt "$shards" ]; do
            cat "$scratch/shard$k.log" >> evidence/paid-work-mutate.log
            line=$(grep '^strength ' "$scratch/shard$k.log" || true)
            if [ -n "$line" ]; then
                n=${line#strength }
                killed=$((killed + ${n%/*})) total=$((total + ${n#*/}))
            else
                result=2
            fi
            k=$((k + 1))
        done
        echo "total strength $killed/$total ($shards shards)" >> evidence/paid-work-mutate.log
        cat evidence/paid-work-mutate.log
        [ "$result" -eq 0 ] && [ "$killed" -eq "$total" ] || exit 1
        exit 0
        ;;
    *)
        printf 'unknown paid-work judge mode: %s\n' "$mode" >&2
        exit 2
        ;;
esac
