#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 || $1 = -h || $1 = --help ]]; then
    printf 'Usage: %s SCENARIO [flashlight-bench flags...]\n' "$0"
    printf 'See benchmarks/README.md for scenarios, settings, and output files.\n'
    exit 0
fi

scenario=$1
shift
for argument in "$@"; do
    if [[ $argument == --* ]]; then
        argument=${argument#-}
    fi
    case "$argument" in
        -url|-url=*|-ca|-ca=*|-cert|-cert=*|-key|-key=*|-admin-cert|-admin-cert=*|-admin-key|-admin-key=*|-scenario|-scenario=*|-setup-only|-setup-only=*|-skip-setup|-skip-setup=*|-start-gate|-start-gate=*)
            printf 'The runner sets %s.\n' "$argument" >&2
            exit 2
            ;;
    esac
done

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-bench.XXXXXXXX")
work=$(cd -- "$work" && pwd -P)
run=${work##*/}
run=${run//./-}
network=$run
server=$run-server
prometheus=$run-prometheus
client=$run-client
data=$run-data
admin=$run-admin

cleanup() {
    local status=$?
    if [[ -n ${output:-} ]]; then
        docker logs "$server" > "$output/server.log" 2>&1 || true
        docker logs "$prometheus" > "$output/prometheus.log" 2>&1 || true
    fi
    docker rm -f -v "$client" "$prometheus" "$server" >/dev/null 2>&1 || true
    docker volume rm "$data" "$admin" >/dev/null 2>&1 || true
    docker network rm "$network" >/dev/null 2>&1 || true
    rm -rf -- "$work"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

if [[ -n ${BENCH_OUTPUT_DIR:-} ]]; then
    mkdir -p -- "$(dirname -- "$BENCH_OUTPUT_DIR")"
    mkdir -- "$BENCH_OUTPUT_DIR"
    output=$(cd -- "$BENCH_OUTPUT_DIR" && pwd -P)
else
    output=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-results.XXXXXXXX")
    output=$(cd -- "$output" && pwd -P)
fi
printf 'Results: %s\n' "$output" >&2

server_cpus=${BENCH_SERVER_CPUS:-4}
client_cpus=${BENCH_CLIENT_CPUS:-2}
max_in_flight=${BENCH_MAX_IN_FLIGHT:-32}
cache_bytes=${BENCH_TARP_VALUE_CACHE_BYTES:-134217728}
segment_bytes=${BENCH_TARP_TARGET_SEGMENT_BYTES:-268435456}
prom_image=${BENCH_PROMETHEUS_IMAGE:-prom/prometheus:v3.5.0@sha256:63805ebb8d2b3920190daf1cb14a60871b16fd38bed42b857a3182bc621f4996}
arch=$(docker version --format '{{.Server.Arch}}')
client_binary=${BENCH_CLIENT_BINARY:-}
if [[ -n $client_binary && $client_binary != /* ]]; then
    client_binary=$PWD/$client_binary
fi
server_image=${BENCH_SERVER_IMAGE:-}
if [[ -z $server_image ]]; then
    docker build --iidfile "$work/image" "$repo" > "$output/build.log" 2>&1 || {
        cat "$output/build.log" >&2
        exit 1
    }
    server_image=$(cat "$work/image")
fi

mkdir -p "$work/bin" "$work/server-tls" "$work/client-tls" "$work/admin-tls" "$work/prometheus-tls" "$work/gate"
chmod 755 "$work/bin" "$work/server-tls" "$work/client-tls" "$work/admin-tls" "$work/prometheus-tls" "$work/gate"
(
    cd -- "$repo"
    git log -1 --format='revision=%H'
    git status --short
    go version
    docker info --format 'docker={{.ServerVersion}} platform={{.OSType}}/{{.Architecture}} cpus={{.NCPU}} memory_bytes={{.MemTotal}}'
    docker image inspect "$server_image" --format 'server_image={{.Id}}'
    printf 'server_cpus=%s\nclient_cpus=%s\nmax_in_flight=%s\ntarp_value_cache_bytes=%s\ntarp_target_segment_bytes=%s\n' \
        "$server_cpus" "$client_cpus" "$max_in_flight" "$cache_bytes" "$segment_bytes"
    printf 'scenario=%q\n' "$scenario"
    printf 'workload_arguments='
    printf ' %q' "$@"
    printf '\n'
    go list -m -f 'workspace_tarp={{.Path}} {{.Version}}' github.com/anaregdesign/tarp
    if [[ -n $client_binary ]]; then
        cp -- "$client_binary" "$work/bin/flashlight-bench"
    else
        CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false \
            -o "$work/bin/flashlight-bench" ./sdk/cmd/flashlight-bench
    fi
    python3 -c 'import hashlib, pathlib, sys; print("client_sha256=" + hashlib.sha256(pathlib.Path(sys.argv[1]).read_bytes()).hexdigest())' \
        "$work/bin/flashlight-bench"
) > "$output/environment.txt"
chmod 755 "$work/bin/flashlight-bench"

make_credentials() {
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 -days 2 \
        -subj /CN=Flashlight-Benchmark-CA -keyout "$work/ca.key" -out "$work/ca.pem" \
        -config /dev/null -addext 'basicConstraints=critical,CA:TRUE' \
        -addext 'keyUsage=critical,keyCertSign'

    local role directory usage subject serial=1
    while read -r role directory usage subject; do
        directory=$work/$directory
        openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 \
            -config /dev/null -subj "/CN=$role" -keyout "$directory/$role.key" -out "$work/$role.csr"
        openssl x509 -req -in "$work/$role.csr" -CA "$work/ca.pem" -CAkey "$work/ca.key" \
            -set_serial "$serial" -sha256 -days 2 -out "$directory/$role.pem" -extfile /dev/stdin <<EOF
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=$usage
subjectAltName=$subject
EOF
        serial=$((serial + 1))
        cp -- "$work/ca.pem" "$directory/ca.pem"
        chmod 644 "$directory/$role.key" "$directory/$role.pem" "$directory/ca.pem"
    done <<EOF
server server-tls serverAuth DNS:flashlight,IP:127.0.0.1
document client-tls clientAuth URI:spiffe://flashlight-bench/document
admin admin-tls clientAuth URI:spiffe://flashlight-bench/admin
prometheus prometheus-tls clientAuth URI:spiffe://flashlight-bench/prometheus
EOF
}
make_credentials > "$output/credentials.log" 2>&1

cat > "$work/prometheus-tls/prometheus.yml" <<'EOF'
scrape_configs:
  - job_name: flashlight
    scheme: https
    scrape_interval: 1s
    scrape_timeout: 900ms
    tls_config:
      ca_file: /bench/ca.pem
      cert_file: /bench/prometheus.pem
      key_file: /bench/prometheus.key
    static_configs:
      - targets: ["flashlight:8080"]
EOF
chmod 644 "$work/prometheus-tls/prometheus.yml"

docker network create "$network" >/dev/null
docker volume create "$data" >/dev/null
docker volume create "$admin" >/dev/null
storage_env=(--env FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES="$cache_bytes"
    --env FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES="$segment_bytes")
docker run --rm --network none --entrypoint /usr/local/bin/flashlight-init \
    --mount "type=volume,source=$data,target=/data" "${storage_env[@]}" "$server_image" > "$output/init.log" 2>&1
docker run --detach --name "$server" --network "$network" --network-alias flashlight \
    --cpus "$server_cpus" --publish 127.0.0.1::8080 \
    --mount "type=volume,source=$data,target=/data" \
    --mount "type=volume,source=$admin,target=/admin" \
    --mount "type=bind,source=$work/server-tls,target=/tls,readonly" \
    --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
    --env FLASHLIGHT_HTTP_MAX_IN_FLIGHT="$max_in_flight" \
    "${storage_env[@]}" \
    --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
    --env FLASHLIGHT_TLS_KEY_FILE=/tls/server.key \
    --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/ca.pem \
    --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://flashlight-bench/document"]' \
    --env 'FLASHLIGHT_TLS_METRICS_CLIENT_URIS=["spiffe://flashlight-bench/prometheus"]' \
    --env 'FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS=["spiffe://flashlight-bench/admin"]' \
    --env FLASHLIGHT_ADMIN_DIR=/admin "$server_image" >/dev/null
docker run --detach --name "$prometheus" --network "$network" --publish 127.0.0.1::9090 \
    --mount "type=bind,source=$work/prometheus-tls,target=/bench,readonly" \
    "$prom_image" --config.file=/bench/prometheus.yml --storage.tsdb.path=/prometheus >/dev/null
docker image inspect "$prom_image" --format 'prometheus_image={{.Id}} {{join .RepoDigests " "}}' >> "$output/environment.txt"

server_url=https://$(docker port "$server" 8080/tcp)
prom_url=http://$(docker port "$prometheus" 9090/tcp)
wait_for_ready() {
    local attempt
    for ((attempt=0; attempt<60; attempt++)); do
        if curl --fail --silent --noproxy '*' --max-time 1 --output /dev/null "$@"; then
            return 0
        fi
        sleep 0.25
    done
    printf 'Readiness timed out for %s\n' "${!#}" >&2
    return 1
}
wait_for_ready --cacert "$work/ca.pem" --cert "$work/client-tls/document.pem" \
    --key "$work/client-tls/document.key" "$server_url/readyz"
wait_for_ready "$prom_url/-/ready"

client_command=(docker run --rm --network "$network" --cpus "$client_cpus"
    --mount "type=bind,source=$work/bin,target=/bench-bin,readonly"
    --mount "type=bind,source=$work/client-tls,target=/tls,readonly"
    --entrypoint /bench-bin/flashlight-bench)
client_flags=(-url https://flashlight:8080 -ca /tls/ca.pem -cert /tls/document.pem -key /tls/document.key -scenario "$scenario")

printf 'Seeding %s\n' "$scenario" >&2
"${client_command[@]}" --mount "type=bind,source=$work/admin-tls,target=/admin-tls,readonly" \
    "$server_image" "${client_flags[@]}" \
    -admin-cert /admin-tls/admin.pem -admin-key /admin-tls/admin.key -setup-only "$@" \
    > "$output/setup.log" 2>&1 || { cat "$output/setup.log" >&2; exit 1; }

printf 'Warming up %s\n' "$scenario" >&2
: > "$output/workload.log"
"${client_command[@]}" --name "$client" --mount "type=bind,source=$work/gate,target=/bench-gate,readonly" \
    "$server_image" "${client_flags[@]}" -skip-setup -start-gate /bench-gate/start "$@" \
    > "$output/workload.json" 2> "$output/workload.log" &
client_pid=$!
while ! grep -qx 'measurement ready' "$output/workload.log"; do
    if ! kill -0 "$client_pid" 2>/dev/null; then
        wait "$client_pid" || true
        cat "$output/workload.log" >&2
        exit 1
    fi
    sleep 0.2
done

exporter=(python3 "$repo/benchmarks/prometheus_report.py" "$prom_url")
"${exporter[@]}" snapshot "$output/prometheus-before.json"
printf 'Measuring %s\n' "$scenario" >&2
touch "$work/gate/start"
client_status=0
wait "$client_pid" || client_status=$?
"${exporter[@]}" snapshot "$output/prometheus-after.json"
"${exporter[@]}" report "$output"
if [[ $client_status -ne 0 ]]; then
    cat "$output/workload.log" >&2
    exit "$client_status"
fi
