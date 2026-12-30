#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
work=$(mktemp -d "$PWD/.pack-judge.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
export PACK_TEST_BIN="$work/bashy" PACK_TEST_PROBE="$work/probe"
go build -o "$PACK_TEST_BIN" ./cmd/bashy
go build -o "$PACK_TEST_PROBE" ./internal/agentos/testdata/pack
export GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)"
export HOME="$work" BASHY_HOME="$work/.bashy" BASHY_AGENTOS_TEST_ISOLATED=1 BASHY_TEST_ISOLATION_ROOT="$work"
go test -v -count=1 ./internal/agentos -run '^Test(YokePack.*|YokeInventory)$' >"$work/log" 2>&1 || { cat "$work/log"; exit 1; }
for rule in Order Interface Names Taken Guards Base Fields Trust Failure Shell MCP Start; do
    grep "^--- PASS: TestYokePack${rule} " "$work/log"
done
