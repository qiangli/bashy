#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
for rule in Order Interface Names Guards Base Fields Trust Failure; do
    result=$(go test -v -count=1 ./internal/agentos -run "^TestYokePack${rule}$") || { echo "$result"; exit 1; }
    echo "$result" | grep "^--- PASS: TestYokePack${rule} "
done
