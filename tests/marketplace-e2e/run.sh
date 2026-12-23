#!/bin/sh
# Run the real apps buyer fence against the directory from this tree's pins.
set -eu
cd "$(dirname "$0")/../.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
awk '/^~~~go$/{body=1;next} /^~~~$/{if(body)exit} body' examples/apps/apps.bsh > "$dir/buyer.go"
cp tests/marketplace-e2e/testdata/market_test.go "$dir/"
GOWORK=off go test -count=1 -timeout=2m -v "$dir/buyer.go" "$dir/market_test.go"
