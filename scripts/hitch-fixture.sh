#!/usr/bin/env bash
# Shared by the live check and benchmark runner. All resources are disposable.

# Hitch v0.23.1, multi-platform OCI indexes.
fixture_hitch_image=ghcr.io/anaregdesign/hitch-store@sha256:0d3f2a8920b3e4d1c63bfec1a3bd72142f0368c76413bdcb5024010b125d0328
fixture_gateway_image=ghcr.io/anaregdesign/hitch-gateway@sha256:755c27807899ddfab4b14e48ac313cf5501b8e850fe208d6baa4a7ede49d64fb
fixture_mode=${HITCH_FIXTURE_MODE:-direct}
case $fixture_mode in
    direct|gateway) ;;
    *) echo 'HITCH_FIXTURE_MODE must be direct or gateway.' >&2; exit 2 ;;
esac
fixture_seeds=1=https://store-1:8443,2=https://store-2:8443,3=https://store-3:8443
fixture_keyspace=flashlight
# Split orders IDs at m, separate document and index records, then split by_status at m.
fixture_splits=flashlight.flashlight:01066f72646572736d,flashlight.flashlight:03,flashlight.flashlight:03066f72646572730962795f7374617475736d
fixture_store_cpus=${HITCH_FIXTURE_STORE_CPUS:-2}
fixture_gateway_cpus=${HITCH_FIXTURE_GATEWAY_CPUS:-2}

fixture_credentials() {
    local role usage subject directory serial=1
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 -days 2 \
        -subj /CN=Flashlight-Disposable-Fixture -keyout "$fixture_dir/ca.key" -out "$fixture_dir/ca.pem" \
        -config /dev/null -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign'
    while read -r role usage subject; do
        directory=$fixture_dir/$role
        mkdir -m 755 "$directory"
        openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 \
            -config /dev/null -subj "/CN=$role" -keyout "$directory/key.pem" -out "$fixture_dir/$role.csr"
        openssl x509 -req -in "$fixture_dir/$role.csr" -CA "$fixture_dir/ca.pem" -CAkey "$fixture_dir/ca.key" \
            -set_serial "$serial" -sha256 -days 2 -out "$directory/cert.pem" -extfile /dev/stdin <<EOF
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=$usage
subjectAltName=$subject
EOF
        serial=$((serial + 1))
        cp -- "$fixture_dir/ca.pem" "$directory/ca.pem"
        chmod 644 "$directory/key.pem" "$directory/cert.pem" "$directory/ca.pem"
    done <<EOF
store-1 serverAuth,clientAuth DNS:store-1,URI:hitch://store/1
store-2 serverAuth,clientAuth DNS:store-2,URI:hitch://store/2
store-3 serverAuth,clientAuth DNS:store-3,URI:hitch://store/3
coordinator clientAuth URI:hitch://coordinator/flashlight-fixture
operator clientAuth URI:hitch://operator/ops
gateway serverAuth DNS:gateway,URI:hitch://gateway/edge
client clientAuth URI:hitch://client/flashlight-fixture
manager clientAuth URI:hitch://operator/ops
application serverAuth DNS:flashlight,IP:127.0.0.1
document clientAuth URI:spiffe://flashlight-fixture/document
prometheus clientAuth URI:spiffe://flashlight-fixture/metrics
EOF
    openssl rand -out "$fixture_dir/gateway/signing-key" 32
    chmod 644 "$fixture_dir/gateway/signing-key"
}

fixture_start_stores() {
    local id incarnation
    incarnation=$(openssl rand -hex 16)
    if [[ -n ${HITCH_FIXTURE_SUBNET:-} ]]; then
        docker network create --subnet "$HITCH_FIXTURE_SUBNET" "$fixture_name" >/dev/null
    else
        docker network create "$fixture_name" >/dev/null
    fi
    local store_network=$fixture_name
    fixture_route=(--network "$fixture_name" --env FLASHLIGHT_HITCH_MODE="$fixture_mode")
    fixture_identity=coordinator
    fixture_admin=operator
    if [[ $fixture_mode == gateway ]]; then
        store_network=$fixture_name-stores
        if [[ -n ${HITCH_FIXTURE_STORE_SUBNET:-} ]]; then
            docker network create --internal --subnet "$HITCH_FIXTURE_STORE_SUBNET" "$store_network" >/dev/null
        else
            docker network create --internal "$store_network" >/dev/null
        fi
        fixture_route+=(--env FLASHLIGHT_HITCH_ENDPOINT=https://gateway:8443)
        fixture_identity=client
        fixture_admin=manager
    else
        fixture_route+=(--env FLASHLIGHT_HITCH_SEEDS="$fixture_seeds")
    fi
    for id in 1 2 3; do
        docker volume create "$fixture_name-store-$id" >/dev/null
        docker run --detach --name "$fixture_name-store-$id" --network "$store_network" --network-alias "store-$id" \
            --cpus "$fixture_store_cpus" \
            --mount "type=volume,source=$fixture_name-store-$id,target=/var/lib/hitch" \
            --mount "type=bind,source=$fixture_dir/store-$id,target=/tls,readonly" \
            --env HITCH_STORE_ID="$id" --env HITCH_STORE_DATA_DIR=/var/lib/hitch \
            --env HITCH_STORE_KEYSPACE_GRANTS=coordinator/flashlight-fixture=flashlight.flashlight,coordinator/flashlight-fixture=flashlight.secondary,coordinator/flashlight-fixture=flashlight.replay,operator/ops=flashlight.flashlight,operator/ops=flashlight.replay \
            --env HITCH_STORE_SEEDS="$fixture_seeds" --env HITCH_STORE_BOOTSTRAP=true \
            --env HITCH_CLUSTER_INCARNATION="$incarnation" --env HITCH_STORE_SPLITS="$fixture_splits" \
            --env HITCH_TLS_CA_FILE=/tls/ca.pem --env HITCH_TLS_CERT_FILE=/tls/cert.pem \
            --env HITCH_TLS_KEY_FILE=/tls/key.pem "$@" "$fixture_hitch_image" >/dev/null
    done
    if [[ $fixture_mode == gateway ]]; then
        # Only Gateway joins both networks. Flashlight receives no Store
        # locations, network membership or coordinator private key.
        docker run --detach --name "$fixture_name-gateway" --network "$store_network" --cpus "$fixture_gateway_cpus" \
            --mount "type=bind,source=$fixture_dir/gateway,target=/tls,readonly" \
            --mount "type=bind,source=$fixture_dir/coordinator,target=/data-client,readonly" \
            --mount "type=bind,source=$fixture_dir/operator,target=/admin,readonly" \
            --env HITCH_GATEWAY_ID=edge --env HITCH_STORE_SEEDS="$fixture_seeds" \
            --env HITCH_TLS_CA_FILE=/tls/ca.pem --env HITCH_TLS_CERT_FILE=/tls/cert.pem \
            --env HITCH_TLS_KEY_FILE=/tls/key.pem --env HITCH_GATEWAY_SIGNING_KEY_FILE=/tls/signing-key \
            --env 'HITCH_GATEWAY_PRINCIPALS=[{"role":"client","id":"flashlight-fixture","keyspaces":["flashlight.flashlight","flashlight.secondary","flashlight.replay"],"cert_file":"/data-client/cert.pem","key_file":"/data-client/key.pem"},{"role":"operator","id":"ops","keyspaces":["flashlight.flashlight","flashlight.replay"],"cert_file":"/admin/cert.pem","key_file":"/admin/key.pem"}]' \
            "$fixture_gateway_image" >/dev/null
        docker network connect --alias gateway "$fixture_name" "$fixture_name-gateway"
    fi
}

fixture_flashlight() {
    docker run "${fixture_route[@]}" \
        --mount "type=bind,source=$fixture_dir/$fixture_identity,target=/hitch-tls,readonly" \
        --env FLASHLIGHT_NAMESPACES="[\"$fixture_keyspace\"]" --env FLASHLIGHT_NAMESPACE="$fixture_keyspace" \
        --env "FLASHLIGHT_HITCH_OPERATION_TIMEOUT=${fixture_timeout:-10s}" \
        --env FLASHLIGHT_HITCH_CA_FILE=/hitch-tls/ca.pem --env FLASHLIGHT_HITCH_CERT_FILE=/hitch-tls/cert.pem \
        --env FLASHLIGHT_HITCH_KEY_FILE=/hitch-tls/key.pem "$@"
}

# Startup without a published port still needs the full Server mTLS policy.
fixture_server() {
    fixture_flashlight \
        --mount "type=bind,source=$fixture_dir/application,target=/tls,readonly" \
        --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
        --env FLASHLIGHT_TLS_CERT_FILE=/tls/cert.pem --env FLASHLIGHT_TLS_KEY_FILE=/tls/key.pem \
        --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/ca.pem \
        --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://flashlight-fixture/document"]' \
        --env 'FLASHLIGHT_TLS_METRICS_CLIENT_URIS=["spiffe://flashlight-fixture/metrics"]' \
        "$@"
}

fixture_wait_for_uninitialized() {
    local attempt
    for ((attempt=0; attempt<12; attempt++)); do
        if fixture_timeout=3s fixture_server --rm "$fixture_image" > "$fixture_dir/startup.log" 2>&1; then
            echo 'Unexpected success opening an uninitialized Keyspace.' >&2
            return 1
        fi
        if grep -Fq 'Flashlight keyspace is not initialized' "$fixture_dir/startup.log"; then
            return 0
        fi
        sleep 0.5
    done
    cat "$fixture_dir/startup.log" >&2
    return 1
}

fixture_init() {
    local indexes=$1
    shift
    fixture_timeout=45s fixture_flashlight --rm --entrypoint /usr/local/bin/flashlight-init \
        --env FLASHLIGHT_INDEXES="$indexes" "$@" "$fixture_image"
}

fixture_start_server() {
    local role=$1
    shift
    fixture_server --detach --name "$fixture_name-$role" --publish 127.0.0.1::8080 \
        "$@" "$fixture_image" >/dev/null
}

fixture_status() {
    curl --silent --noproxy '*' --max-time 2 --output /dev/null --write-out '%{http_code}' \
        --cacert "$fixture_dir/ca.pem" --cert "$fixture_dir/document/cert.pem" \
        --key "$fixture_dir/document/key.pem" "$1"
}

fixture_wait_for_status() {
    local url=$1 want=$2 attempt status
    for ((attempt=0; attempt<120; attempt++)); do
        if status=$(fixture_status "$url") && [[ $status = "$want" ]]; then
            return 0
        fi
        sleep 0.25
    done
    printf 'Timed out waiting for %s to return HTTP %s, last status %s.\n' "$url" "$want" "$status" >&2
    return 1
}

fixture_collect_logs() {
    local destination=$1 role
    if [[ $fixture_mode == gateway ]]; then
        docker logs "$fixture_name-gateway" > "$destination/gateway.log" 2>&1 || true
    fi
    for role in server store-1 store-2 store-3; do
        docker logs "$fixture_name-$role" > "$destination/$role.log" 2>&1 || true
    done
}

fixture_cleanup() {
    docker rm -f "$fixture_name-server" "$fixture_name-store-1" "$fixture_name-store-2" "$fixture_name-store-3" \
        >/dev/null 2>&1 || true
    docker volume rm "$fixture_name-store-1" "$fixture_name-store-2" "$fixture_name-store-3" \
        >/dev/null 2>&1 || true
    if [[ $fixture_mode == gateway ]]; then
        docker rm -f "$fixture_name-gateway" >/dev/null 2>&1 || true
        docker network rm "$fixture_name-stores" >/dev/null 2>&1 || true
    fi
    docker network rm "$fixture_name" >/dev/null 2>&1 || true
}
