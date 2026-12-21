#!/usr/bin/env bash
# Usage: benchmarks/projection.sh [baseline-ref]
# Compare the selected worker with the current one by running twice. Use the
# same Hitch image, Go dependencies, workload and disposable topology for both.
set -euo pipefail
repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo"
source scripts/hitch-fixture.sh
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-projection.XXXXXXXX")
fixture_dir=$(cd -- "$fixture_dir" && pwd -P)
fixture_name=${fixture_dir##*/}
fixture_name=${fixture_name//./-}
cleanup() {
    local status=$?
    if [[ $status != 0 ]]; then
        for id in 1 2 3; do docker logs --tail=20 "$fixture_name-store-$id" >&2 || true; done
    fi
    docker rm -f "$fixture_name-client" >/dev/null 2>&1 || true
    fixture_cleanup
    rm -rf -- "$fixture_dir"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

work="$fixture_dir/src"
mkdir -p "$work/sdks"
if [[ $# == 1 ]]; then
    revision=$(git rev-parse --verify --end-of-options "$1^{commit}")
    git archive "$revision" server go.work pb sdks/go | tar -x -C "$work"
    # Compare the same workload. Earlier releases kept the projection
    # implementation under the server module.
    if [[ -f "$work/sdks/go/direct/go.mod" ]]; then
        cp server/integration/projection_benchmark_test.go "$work/server/integration/"
    else
        rm -f "$work/server/internal/hitchstore/projection_benchmark_test.go"
        sed 's@flashlight/sdks/go/direct/@flashlight/server/internal/@g' \
            server/integration/projection_benchmark_test.go > "$work/server/integration/projection_benchmark_test.go"
    fi
elif [[ $# == 0 ]]; then
    revision="$(git rev-parse HEAD) + working tree"
    cp -R go.work server pb "$work/"
    cp -R sdks/go "$work/sdks/"
else
    echo 'usage: benchmarks/projection.sh [baseline-ref]' >&2
    exit 2
fi
if [[ $fixture_mode == gateway ]]; then
    printf 'gateway=%s gateway_cpus=%s\n' "$fixture_gateway_image" "$fixture_gateway_cpus" >&2
fi
printf 'mode=%s source=%s store=%s cpus/store=%s client_cpus=4\n' "$fixture_mode" "$revision" "$fixture_hitch_image" "$fixture_store_cpus" >&2
arch=$(docker version --format '{{.Server.Arch}}')
docker info --format 'docker={{.ServerVersion}} {{.OSType}}/{{.Architecture}} kernel={{.KernelVersion}} cpus={{.NCPU}} memory_bytes={{.MemTotal}}' >&2
python3 - "$work" <<'PYTHON' >&2
import hashlib
from pathlib import Path
import sys
source = Path(sys.argv[1])
digest = hashlib.sha256()
for path in sorted(p for p in source.rglob("*") if p.is_file()):
    digest.update(path.relative_to(source).as_posix().encode() + b"\0")
    digest.update(hashlib.sha256(path.read_bytes()).digest())
print("workspace_tree_sha256=" + digest.hexdigest())
PYTHON
GOFLAGS= GOWORK="$work/go.work" CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C "$work/server" test -mod=readonly -c \
    -o "$fixture_dir/measure" ./integration
go version -m "$fixture_dir/measure" >&2
fixture_credentials > "$fixture_dir/credentials.log" 2>&1
fixture_start_stores --env 'HITCH_STORE_MESSAGING=[{"keyspace":"flashlight.flashlight","id":"changes","partitions":1,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"]},"retention_bytes":1048576,"retain_until_ack":true}]'
fixture_flashlight --rm --name "$fixture_name-client" --cpus 4 --entrypoint /measure \
    --mount "type=bind,source=$fixture_dir/measure,target=/measure,readonly" \
    --env FLASHLIGHT_PROJECTION_BENCHMARK=disposable "$fixture_hitch_image" \
    -test.run '^TestLiveProjectionBenchmark$' -test.timeout 16m | \
    awk '/^PASS$/ { passed=1; next } { print; fflush() } END { exit !passed }'
