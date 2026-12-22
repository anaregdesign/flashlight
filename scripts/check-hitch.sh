#!/usr/bin/env bash
set -euo pipefail

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
# shellcheck source=scripts/hitch-fixture.sh
source "$repo/scripts/hitch-fixture.sh"
if (( $# == 0 )); then
    "$repo/scripts/check-hitch.sh" direct
    exec "$repo/scripts/check-hitch.sh" gateway
fi
if (( $# != 1 )) || [[ $1 != direct && $1 != gateway ]]; then
    echo 'usage: scripts/check-hitch.sh [direct|gateway]' >&2
    exit 2
fi
fixture_mode=$1
echo "Testing Hitch SDK in $fixture_mode mode"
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
fixture_start_stores --env 'HITCH_STORE_MESSAGING=[
  {"keyspace":"flashlight.flashlight","id":"changes","partitions":1,"publishers":["flashlight-fixture"],
   "groups":{"flashlight-projections":["flashlight-fixture"],"external":["flashlight-fixture"]},
   "retention_bytes":1048576,"retain_until_ack":true},
  {"keyspace":"flashlight.secondary","id":"changes","partitions":1,"publishers":["flashlight-fixture"],
   "groups":{"flashlight-projections":["flashlight-fixture"],"external":["flashlight-fixture"]},
   "retention_bytes":1048576,"retain_until_ack":true},
  {"keyspace":"flashlight.replay","id":"changes","partitions":1,"publishers":["flashlight-fixture"],
   "groups":{"audit":["flashlight-fixture"]},"protected_groups":["audit"],
   "retention_bytes":1048576,"retention_millis":2000}
]'
fixture_wait_for_uninitialized
# Probe via the normal startup path and require an explicit denial, so an
# unavailable or uninitialized Keyspace cannot masquerade as isolation.
if fixture_keyspace=outside fixture_server --rm "$fixture_image" >"$fixture_dir/denied.log" 2>&1 ||
    ! grep -Fq 'permission_denied' "$fixture_dir/denied.log"; then
    echo 'Expected an explicit denial for the ungranted Keyspace.' >&2
    exit 1
fi
feed='{"topic":"changes","partitions":1,"collections":["tickets","notes"]}'
management_job() {
    docker run --rm "${fixture_route[@]}" --entrypoint /usr/local/bin/flashlight-manage \
        --mount "type=bind,source=$fixture_dir/$fixture_admin,target=/operator,readonly" \
        --env FLASHLIGHT_NAMESPACE="$fixture_keyspace" \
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
]' --env FLASHLIGHT_CHANGES="$feed" --env 'FLASHLIGHT_TTL_COLLECTIONS=["temporary"]' > "$fixture_dir/init.log" 2>&1
fixture_keyspace=secondary fixture_init '[{"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]}]' --env FLASHLIGHT_CHANGES="$feed"
# Both Keyspaces have a configured projection Group. The data identity can
# initialize secondary, but the operator is only granted flashlight and replay.
if fixture_keyspace=secondary manage forbidden >"$fixture_dir/admin-denied.log" 2>&1 ||
    ! grep -Fq 'permission_denied' "$fixture_dir/admin-denied.log"; then
    echo 'Expected subscription management outside the operator grant to fail.' >&2
    exit 1
fi
groups_json='[{"uri":"spiffe://flashlight-fixture/document","group":"external"}]'
fixture_start_server server --env 'FLASHLIGHT_NAMESPACES=["flashlight","secondary"]' --env FLASHLIGHT_TLS_CHANGE_GROUPS="$groups_json"
fixture_start_server peer --env 'FLASHLIGHT_NAMESPACES=["flashlight","secondary"]' --env FLASHLIGHT_TLS_CHANGE_GROUPS="$groups_json"

if [[ $fixture_mode == gateway ]]; then
    # Only Gateway may be present on both networks. Docker's isolated
    # bridge has no published Store ports or external routes.
    docker network inspect "$fixture_name-stores" | jq -e --arg name "$fixture_name" '
        .[0].Internal and
        ([.[0].Containers[].Name] | sort == [$name+"-gateway", $name+"-store-1", $name+"-store-2", $name+"-store-3"])'
    docker inspect "$fixture_name-server" "$fixture_name-peer" | jq -e --arg name "$fixture_name" '
        all(.[]; (.NetworkSettings.Networks | keys) == [$name] and
            (.Config.Env | all(startswith("FLASHLIGHT_HITCH_SEEDS=") | not)))'
fi

export FLASHLIGHT_TEST_URL="https://$(docker port "$fixture_name-server" 8080/tcp)"
export FLASHLIGHT_TEST_PEER_URL="https://$(docker port "$fixture_name-peer" 8080/tcp)"
export FLASHLIGHT_TEST_CERT_DIR="$fixture_dir/document"
fixture_wait_for_status server readyz 204
fixture_wait_for_status peer readyz 204
go -C server test -mod=readonly -count=1 -run '^TestLiveHitch(Peer|TTL)?$' -v ./integration | tee "$fixture_dir/document.log"
grep -q '^--- PASS: TestLiveHitchTTL ' "$fixture_dir/document.log"

check_changes() {
    go -C server test -mod=readonly -count=1 -timeout=120s -run "^$1$" -v ./integration
}
check_changes TestLiveChanges
manage worker
fixture_flashlight --detach --name "$fixture_name-worker" --entrypoint /usr/local/bin/flashlight-project \
    --env FLASHLIGHT_PROJECTION_BATCH_KEYS=1 --env FLASHLIGHT_PROJECTION_MIN_INTERVAL=5ms \
    --publish 127.0.0.1::8081 --env FLASHLIGHT_HEALTH_ADDR=:8081 \
    --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture --env FLASHLIGHT_PROJECTION_CONSUMER=worker "$fixture_image" >/dev/null
fixture_wait_for_status worker livez 204
fixture_wait_for_status worker readyz 204
check_changes TestLiveProjection
docker stop --time 10 "$fixture_name-worker" >/dev/null
check_changes TestLiveBeforeRebuild
# The parent is a private mktemp directory. Only its empty child is shared
# with the non-root container, which creates a private checkpoint as UID 65532.
mkdir "$fixture_dir/rebuild"
chmod 0777 "$fixture_dir/rebuild"
rebuild=(
    --rm --entrypoint /usr/local/bin/flashlight-rebuild
    --env FLASHLIGHT_REBUILD_RUN_ID=fixture
    --env FLASHLIGHT_REBUILD_CHECKPOINT_FILE=/repair/checkpoint
    --env FLASHLIGHT_PROJECTION_MIN_INTERVAL=5ms
)
repair_mount="type=bind,source=$fixture_dir/rebuild,target=/repair"
fixture_flashlight "${rebuild[@]}" --mount "$repair_mount" "$fixture_image"
[[ -s "$fixture_dir/rebuild/checkpoint" ]]
# A completed resume must validate its scope without publishing a new file.
fixture_flashlight "${rebuild[@]}" --mount "$repair_mount,readonly" --env FLASHLIGHT_REBUILD_RESUME=true "$fixture_image"
check_changes TestLiveAfterRebuild
# A separate uncheckpointed pass derives fresh work and leaves counts intact.
fixture_flashlight --rm --entrypoint /usr/local/bin/flashlight-rebuild "$fixture_image"
check_changes TestLiveAfterRebuild
manage replacement
fixture_flashlight --detach --name "$fixture_name-replacement" --entrypoint /usr/local/bin/flashlight-project \
    --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture --env FLASHLIGHT_PROJECTION_CONSUMER=replacement "$fixture_image" >/dev/null
check_changes TestLiveCatchUp
manage replacement --env 'FLASHLIGHT_SUBSCRIPTIONS=[{"group":"filtered","principal":"flashlight-fixture","collection":"tickets","retention":"protected","start":"latest"}]'
fixture_start_server filter --env 'FLASHLIGHT_TLS_CHANGE_GROUPS=[{"uri":"spiffe://flashlight-fixture/document","group":"filtered"}]'
export FLASHLIGHT_TEST_FILTER_URL="https://$(docker port "$fixture_name-filter" 8080/tcp)"
fixture_wait_for_status filter readyz 204
check_changes TestLiveFiltered
docker stop --time 10 "$fixture_name-replacement" "$fixture_name-filter" >/dev/null

# The replay Group expires independently of the unstarted protected audit Group.
fixture_keyspace=replay
fixture_init '[]' --env FLASHLIGHT_CHANGES="$feed"
management_job --env 'FLASHLIGHT_SUBSCRIPTIONS=[{"group":"optional","principal":"flashlight-fixture","retention":"replay","start":"origin"}]'
fixture_start_server replay --env 'FLASHLIGHT_TLS_CHANGE_GROUPS=[{"uri":"spiffe://flashlight-fixture/document","group":"optional"}]'
export FLASHLIGHT_TEST_REPLAY_URL="https://$(docker port "$fixture_name-replay" 8080/tcp)"
fixture_wait_for_status replay readyz 204
check_changes TestLiveReplayExpiry
docker stop --time 10 "$fixture_name-replay" >/dev/null
fixture_keyspace=flashlight

if fixture_init '[]' > "$fixture_dir/reinit.log" 2>&1 || ! grep -Fq 'requires an empty Hitch keyspace' "$fixture_dir/reinit.log"; then
    echo 'Initializer did not refuse a populated Keyspace.' >&2
    exit 1
fi

check_outage() {
    docker stop --time 10 "$@" >/dev/null
    fixture_wait_for_status server readyz 503
    fixture_wait_for_status server livez 204
    docker start "$@" >/dev/null
    fixture_wait_for_status server readyz 204
}
if [[ $fixture_mode == gateway ]]; then
    check_outage "$fixture_name-gateway"
fi
check_outage "$fixture_name-store-1" "$fixture_name-store-2" "$fixture_name-store-3"

docker restart --time 10 "$fixture_name-server" >/dev/null
export FLASHLIGHT_TEST_URL="https://$(docker port "$fixture_name-server" 8080/tcp)"
fixture_wait_for_status server readyz 204
go -C server test -mod=readonly -count=1 -run '^TestLive(Hitch|Changes)Reopen$' -v ./integration

# Exercise the public Direct SDK in the same isolated topology. The test
# process borrows a coordinator (or Gateway client) and never opens a listener.
arch=$(docker version --format '{{.Server.Arch}}')
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C server test -mod=readonly -c -o "$fixture_dir/embed" ./integration
chmod 755 "$fixture_dir/embed"
fixture_flashlight --rm --entrypoint /embed \
    --mount "type=bind,source=$fixture_dir/embed,target=/embed,readonly" \
    --env FLASHLIGHT_DIRECT_FIXTURE=disposable "$fixture_image" -test.v -test.run '^TestLiveDirect$'
go -C server test -mod=readonly -count=1 -run '^TestLiveReadDirectWrite$' -v ./integration

manage hosted-projector
# The test binary imports public packages only and hosts the API on loopback.
# Remove the image's standalone listener defaults from its environment.
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" scripts/build-host-consumer.sh "$fixture_dir/consumer"
chmod 755 "$fixture_dir/consumer"
unset FLASHLIGHT_LISTEN_ADDR FLASHLIGHT_HTTP_READ_TIMEOUT FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT
unset FLASHLIGHT_HTTP_IDLE_TIMEOUT FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT FLASHLIGHT_HTTP_MAX_HEADER_BYTES
fixture_flashlight --rm --entrypoint /consumer \
    --mount "type=bind,source=$fixture_dir/consumer,target=/consumer,readonly" \
    --mount "type=bind,source=$fixture_dir/application,target=/tls,readonly" \
    --mount "type=bind,source=$fixture_dir/document,target=/app,readonly" \
    --mount "type=bind,source=$fixture_dir/prometheus,target=/monitor,readonly" \
    --env FLASHLIGHT_LISTEN_ADDR --env FLASHLIGHT_HTTP_READ_TIMEOUT --env FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT \
    --env FLASHLIGHT_HTTP_IDLE_TIMEOUT --env FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT --env FLASHLIGHT_HTTP_MAX_HEADER_BYTES \
    --env 'FLASHLIGHT_NAMESPACES=["flashlight","secondary"]' --env FLASHLIGHT_HTTP_MAX_IN_FLIGHT=1 \
    --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/ca.pem --env "FLASHLIGHT_TLS_CHANGE_GROUPS=$groups_json" \
    --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://flashlight-fixture/document"]' \
    --env 'FLASHLIGHT_TLS_METRICS_CLIENT_URIS=["spiffe://flashlight-fixture/metrics"]' \
    --env FLASHLIGHT_PROJECTION_PRINCIPAL=flashlight-fixture --env FLASHLIGHT_PROJECTION_CONSUMER=hosted-projector \
    --env "FIXTURE_PEER=https://$fixture_name-server:8080" "$fixture_image" -test.v -test.run '^TestExternalHost$' \
    | tee "$fixture_dir/consumer.log"
grep -q '^--- PASS: TestExternalHost ' "$fixture_dir/consumer.log"
grep -q '^    --- PASS: TestExternalHost/projection ' "$fixture_dir/consumer.log"
