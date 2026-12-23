#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp)
workloads=$(mktemp)
trap 'rm -f "$out" "$workloads"' EXIT
(
  cd formal
  lake env leanchecker Configuration
  lake env leanchecker Namespace
  lake env lean -DwarningAsError=true --run ../scripts/verify-namespace.lean | diff -u ../server/internal/config/testdata/namespace.tsv -
  lake env lean -DwarningAsError=true --run ../scripts/verify-configuration.lean > "$out" || { cat "$out" >&2; exit 1; }
)
diff -u server/internal/config/testdata/configuration.tsv "$out"
go test -count=1 -v ./server/internal/config -run '^Test(NamespaceOracle|Configuration|SensitiveSetting|SeedGrammar)' -args -check-config-reference
(
  cd formal
  lake env lean -DwarningAsError=true --run ../scripts/verify-worker-scheduling.lean > "$workloads"
)
go test -count=1 -v ./server/internal/config -run '^TestWorkerSelectionOracle$' -args -worker-selection-oracle "$workloads"
(
  cd formal
  lake env lean -DwarningAsError=true --run ../scripts/verify-namespace-ack.lean | diff -u ../sdks/go/direct/hitchstore/testdata/namespace_ack.tsv -
)
go test -count=1 -v ./sdks/go/direct/hitchstore -run '^Test(Namespace|ProjectionRechecksOwnership)'
