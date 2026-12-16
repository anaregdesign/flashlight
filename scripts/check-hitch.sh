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
        docker logs "$fixture_name-worker" > "$fixture_dir/worker.log" 2>&1 || true
        docker logs "$fixture_name-peer" > "$fixture_dir/peer.log" 2>&1 || true
        tail -n 35 "$fixture_dir"/*.log >&2 || true
    fi
    docker rm -f "$fixture_name-replay" "$fixture_name-filter" "$fixture_name-replacement" "$fixture_name-worker" "$fixture_name-peer" >/dev/null 2>&1 || true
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

# Verify the worker entrypoints in both local and published images.
for command in flashlight-project flashlight-rebuild flashlight-manage; do
    if output=$(docker run --rm --entrypoint "/usr/local/bin/$command" "$fixture_image" unexpected 2>&1) ||
        [[ "$output" != *'accepts no command-line arguments'* ]]; then
        printf '%s did not reject an unexpected argument: %s\n' "$command" "$output" >&2
        exit 1
    fi
done

cd -- "$repo"
fixture_credentials > "$fixture_dir/credentials.log" 2>&1
fixture_start_stores --env 'HITCH_STORE_MESSAGING=[{"keyspace":"flashlight","id":"changes","partitions":1,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"],"external":["flashlight-fixture"]},"retention_bytes":1048576,"retain_until_ack":true},{"keyspace":"replay","id":"changes","partitions":1,"publishers":["flashlight-fixture"],"groups":{"audit":["flashlight-fixture"]},"protected_groups":["audit"],"retention_bytes":1048576,"retention_millis":2000}]'
fixture_wait_for_uninitialized
feed='{"topic":"changes","partitions":1,"collections":["tickets","notes"]}'
management_job() {
    docker run --rm --network "$fixture_name" --entrypoint /usr/local/bin/flashlight-manage \
        --mount "type=bind,source=$fixture_dir/operator,target=/operator,readonly" \
        --env FLASHLIGHT_DATABASE="$fixture_keyspace" --env FLASHLIGHT_HITCH_SEEDS="$fixture_seeds" \
        --env FLASHLIGHT_HITCH_CA_FILE=/operator/ca.pem --env FLASHLIGHT_HITCH_OPERATOR_CERT_FILE=/operator/cert.pem \
        --env FLASHLIGHT_HITCH_OPERATOR_KEY_FILE=/operator/key.pem --env FLASHLIGHT_CHANGES="$feed" \
        "$@" "$fixture_image"
}
manage() {
    management_job --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture \
        --env FLASHLIGHT_PROJECTION_WORKERS="[\"$1\"]" "${@:2}"
}
fixture_init '[
  {"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_2","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_3","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"orders","name":"status_4","fields":[{"path":["status"],"type":"string"}]},
  {"collection":"tickets","name":"by_status","async":true,"count":true,"fields":[{"path":["status"],"type":"string"}]}
]' --env FLASHLIGHT_CHANGES="$feed" > "$fixture_dir/init.log" 2>&1
fixture_keyspace=secondary fixture_init '[]'
groups_json='[{"uri":"spiffe://flashlight-fixture/document","group":"external"}]'
fixture_start_server server --env 'FLASHLIGHT_DATABASES=["flashlight","secondary"]' --env FLASHLIGHT_TLS_CHANGE_GROUPS="$groups_json"
fixture_start_server peer --env 'FLASHLIGHT_DATABASES=["flashlight","secondary"]' --env FLASHLIGHT_TLS_CHANGE_GROUPS="$groups_json"

export FLASHLIGHT_TEST_URL="https://$(docker port "$fixture_name-server" 8080/tcp)"
export FLASHLIGHT_TEST_PEER_URL="https://$(docker port "$fixture_name-peer" 8080/tcp)"
export FLASHLIGHT_TEST_CERT_DIR="$fixture_dir/document"
fixture_wait_for_status "$FLASHLIGHT_TEST_URL/readyz" 204
fixture_wait_for_status "$FLASHLIGHT_TEST_PEER_URL/readyz" 204
go test -mod=readonly -count=1 -run '^TestLiveHitch(Peer)?$' -v ./server/integration

check_changes() {
    go test -mod=readonly -count=1 -timeout=120s -run "^$1$" -v ./server/integration
}
check_changes TestLiveChanges
manage worker
fixture_flashlight --detach --name "$fixture_name-worker" --entrypoint /usr/local/bin/flashlight-project \
    --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture --env FLASHLIGHT_PROJECTION_CONSUMER=worker "$fixture_image" >/dev/null
check_changes TestLiveProjection
docker stop --time 10 "$fixture_name-worker" >/dev/null
check_changes TestLiveBeforeRebuild
fixture_flashlight --rm --entrypoint /usr/local/bin/flashlight-rebuild "$fixture_image"
check_changes TestLiveAfterRebuild
manage replacement
fixture_flashlight --detach --name "$fixture_name-replacement" --entrypoint /usr/local/bin/flashlight-project \
    --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture --env FLASHLIGHT_PROJECTION_CONSUMER=replacement "$fixture_image" >/dev/null
check_changes TestLiveCatchUp
manage replacement --env 'FLASHLIGHT_SUBSCRIPTIONS=[{"group":"filtered","principal":"flashlight-fixture","collection":"tickets","retention":"protected","start":"latest"}]'
fixture_start_server filter --env 'FLASHLIGHT_TLS_CHANGE_GROUPS=[{"uri":"spiffe://flashlight-fixture/document","group":"filtered"}]'
export FLASHLIGHT_TEST_FILTER_URL="https://$(docker port "$fixture_name-filter" 8080/tcp)"
fixture_wait_for_status "$FLASHLIGHT_TEST_FILTER_URL/readyz" 204
check_changes TestLiveFiltered
docker stop --time 10 "$fixture_name-replacement" "$fixture_name-filter" >/dev/null

# The replay Group expires independently of the unstarted protected audit Group.
fixture_keyspace=replay
fixture_init '[]' --env FLASHLIGHT_CHANGES="$feed"
management_job --env 'FLASHLIGHT_SUBSCRIPTIONS=[{"group":"optional","principal":"flashlight-fixture","retention":"replay","start":"origin"}]'
fixture_start_server replay --env 'FLASHLIGHT_TLS_CHANGE_GROUPS=[{"uri":"spiffe://flashlight-fixture/document","group":"optional"}]'
export FLASHLIGHT_TEST_REPLAY_URL="https://$(docker port "$fixture_name-replay" 8080/tcp)"
fixture_wait_for_status "$FLASHLIGHT_TEST_REPLAY_URL/readyz" 204
check_changes TestLiveReplayExpiry
docker stop --time 10 "$fixture_name-replay" >/dev/null
fixture_keyspace=flashlight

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
