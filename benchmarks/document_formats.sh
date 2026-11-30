#!/usr/bin/env bash
set -euo pipefail

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
runner='
set -eu
cd "$1"
go version
go test -mod=readonly -count=1 -run "^TestDocumentFormatStorage$" -v ./server/internal/tarpstore
go test -mod=readonly -run "^$" -bench "^BenchmarkDocuments$" -benchmem \
    -count="${BENCH_COUNT:-3}" -benchtime="${BENCH_TIME:-1s}" \
    -cpu="${BENCH_CPU:-4}" ./server/internal/tarpstore
'

if [[ -n ${BENCH_IMAGE:-} ]]; then
    docker run --rm --cpus "${BENCH_CPU:-4}" \
        --mount "type=bind,source=$repo,target=/workspace,readonly" \
        --env BENCH_COUNT --env BENCH_TIME --env BENCH_CPU \
        "$BENCH_IMAGE" sh -c "$runner" benchmark /workspace
else
    sh -c "$runner" benchmark "$repo"
fi
