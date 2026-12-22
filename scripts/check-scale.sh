#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
source scripts/hitch-fixture.sh
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-scale.XXXXXXXX")
fixture_dir=$(cd -- "$fixture_dir" && pwd -P)
fixture_name=flashlight-scale-$(openssl rand -hex 6)
cleanup(){
    fixture_cleanup
    rm -rf -- "$fixture_dir"
}
trap cleanup EXIT
fixture_credentials > "$fixture_dir/credentials.log" 2>&1
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C server test -mod=readonly -c -o "$fixture_dir/runner" ./integration
chmod 755 "$fixture_dir/runner"
fixture_start_stores --env 'HITCH_STORE_MESSAGING=[
  {"keyspace":"flashlight.flashlight","id":"changes","partitions":257,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"]},"retention_bytes":4194304,"retain_until_ack":true},
  {"keyspace":"flashlight.replay","id":"changes","partitions":257,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"]},"retention_bytes":4194304,"retain_until_ack":true}
]'
fixture_flashlight --rm --entrypoint /runner \
    --mount "type=bind,source=$fixture_dir/runner,target=/runner,readonly" \
    --mount "type=bind,source=$fixture_dir/$fixture_admin,target=/operator,readonly" \
    --env FLASHLIGHT_SCALE_FIXTURE=disposable "$fixture_hitch_image" -test.v -test.run '^Test(ScaleProjection|LiveTTLRecovery)$' -test.timeout=5m | tee "$fixture_dir/scale.log"
grep -q '^--- PASS: TestScaleProjection ' "$fixture_dir/scale.log"
grep -q '^--- PASS: TestLiveTTLRecovery ' "$fixture_dir/scale.log"
