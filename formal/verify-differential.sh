#!/bin/sh
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export FLASHLIGHT_LEAN_CASES="$tmp/cases.json"
lake env lean -DwarningAsError=true --run Differential.lean > "$FLASHLIGHT_LEAN_CASES" || {
    cat "$FLASHLIGHT_LEAN_CASES" >&2
    exit 1
}
cd ..
GOWORK="$PWD/go.work" go test -count=1 -tags leandiff -v -run '^TestLean(SDK|Store|Governor)$' \
    ./sdks/go ./server/internal/hitchstore ./server/internal/governor > "$tmp/results" 2>&1 || {
    cat "$tmp/results" >&2
    exit 1
}
cat "$tmp/results"
for suite in SDK Store Governor; do
    grep -q "^--- PASS: TestLean$suite " "$tmp/results"
done
