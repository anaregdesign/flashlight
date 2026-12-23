#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
python3 scripts/check-ttl-terms.py
out=$(mktemp -d)
trap 'rm -rf -- "$out"' EXIT
(
    cd formal
    lake env leanchecker -v DocumentTTL
    lake env lean -DwarningAsError=true --run ../scripts/verify-ttl.lean > "$out/ttl" || { cat "$out/ttl"; exit 1; }
)
go test -count=1 -v -run '^Test(DocumentTTLOracle|TTLFences|TTLWalk)$' ./sdks/go/direct/hitchstore -args -ttl-oracle "$out/ttl" | tee "$out/result"
go test -count=1 -v -run '^TestDocumentTTLLifetime$' ./sdks/go/direct | tee -a "$out/result"
for test in TestDocumentTTLOracle TestTTLFences TestTTLWalk TestDocumentTTLLifetime; do
    grep -q "^--- PASS: $test " "$out/result"
done
