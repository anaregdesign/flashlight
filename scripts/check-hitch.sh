#!/usr/bin/env bash
set -euo pipefail

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
# shellcheck source=scripts/hitch-fixture.sh
source "$repo/scripts/hitch-fixture.sh"
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-hitch.XXXXXXXX")
fixture_dir=$(cd -- "$fixture_dir" && pwd -P)
fixture_name=${fixture_dir##*/}
fixture_name=${fixture_name//./-}
fixture_image=${FLASHLIGHT_TEST_IMAGE:-flashlight-hitch-check:$fixture_name}

cleanup() {
    local status=$?
    if [[ $status != 0 ]]; then
        fixture_collect_logs "$fixture_dir"
        docker logs "$fixture_name-peer" > "$fixture_dir/peer.log" 2>&1 || true
        tail -n 35 "$fixture_dir"/*.log >&2 || true
    fi
    docker rm -f "$fixture_name-peer" >/dev/null 2>&1 || true
    fixture_cleanup
    if [[ -z ${FLASHLIGHT_TEST_IMAGE:-} ]]; then
        docker image rm "$fixture_image" >/dev/null 2>&1 || true
    fi
    rm -rf -- "$fixture_dir"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

if [[ -z ${FLASHLIGHT_TEST_IMAGE:-} ]]; then
    docker build --tag "$fixture_image" "$repo" > "$fixture_dir/build.log" 2>&1
fi

cd -- "$repo"
fixture_credentials > "$fixture_dir/credentials.log" 2>&1
fixture_start_stores
fixture_wait_for_uninitialized
fixture_init '[
  {"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_2","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_3","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_4","fields":[{"path":["status"],"type":"string"}]}
]' > "$fixture_dir/init.log" 2>&1
fixture_start_server server
fixture_start_server peer

export FLASHLIGHT_TEST_URL="https://$(docker port "$fixture_name-server" 8080/tcp)"
export FLASHLIGHT_TEST_PEER_URL="https://$(docker port "$fixture_name-peer" 8080/tcp)"
export FLASHLIGHT_TEST_CERT_DIR="$fixture_dir/document"
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/readyz" 204
fixture_wait_for_status "$FLASHLIGHT_TEST_PEER_URL/readyz" 204
go test -mod=readonly -count=1 -run '^TestLiveHitch(Peer)?$' -v ./server/integration

if fixture_init '[]' > "$fixture_dir/reinit.log" 2>&1 || ! grep -Fq 'requires an empty Hitch keyspace' "$fixture_dir/reinit.log"; then
    echo 'Initializer did not refuse a populated Keyspace.' >&2
    exit 1
fi

docker stop --time 10 "$fixture_name-store-1" "$fixture_name-store-2" "$fixture_name-store-3" >/dev/null
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/readyz" 503
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/livez" 204
docker start "$fixture_name-store-1" "$fixture_name-store-2" "$fixture_name-store-3" >/dev/null
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/readyz" 204

docker restart --time 10 "$fixture_name-server" >/dev/null
export FLASHLIGHT_TEST_URL="https://$(docker port "$fixture_name-server" 8080/tcp)"
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/readyz" 204
go test -mod=readonly -count=1 -run '^TestLiveHitchReopen$' -v ./server/integration
