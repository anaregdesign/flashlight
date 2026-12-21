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
        -url|-url=*|-ca|-ca=*|-cert|-cert=*|-key|-key=*|-scenario|-scenario=*|-collection|-collection=*|-setup-only|-setup-only=*|-skip-setup|-skip-setup=*|-start-gate|-start-gate=*)
            printf 'The runner sets %s.\n' "$argument" >&2
            exit 2
            ;;
    esac
done

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
# shellcheck source=scripts/hitch-fixture.sh
source "$repo/scripts/hitch-fixture.sh"
case "$scenario" in
    indexed-query|indexed-query-projected|indexed-export)
        indexes='[{"collection":"bench-'"$scenario"'","name":"by_tenant_updated","fields":[{"path":["tenant"],"type":"string"},{"path":["updated_at"],"type":"timestamp"}]}]'
        ;;
    point-mixed|batch-enrichment|hot-transaction|batch-ingest|rolling-retention|collection-scan)
        indexes='[]'
        ;;
    *)
        printf 'Unknown scenario: %s\n' "$scenario" >&2
        exit 2
        ;;
esac
revision=$(git -C "$repo" rev-parse HEAD)
status=$(git -C "$repo" status --porcelain)
tree=clean
if [[ -n $status ]]; then
    tree=dirty
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-bench.XXXXXXXX")
work=$(cd -- "$work" && pwd -P)
run=${work##*/}
run=${run//./-}
network=$run
server=$run-server
prometheus=$run-prometheus
client=$run-client
fixture_dir=$work
fixture_name=$run
fixture_timeout=10s

cleanup() {
    local status=$?
    if [[ -n ${output:-} ]]; then
        fixture_collect_logs "$output"
        docker logs "$prometheus" > "$output/prometheus.log" 2>&1 || true
    fi
    docker rm -f -v "$client" "$prometheus" >/dev/null 2>&1 || true
    fixture_cleanup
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
prom_image=${BENCH_PROMETHEUS_IMAGE:-prom/prometheus:v3.5.0@sha256:63805ebb8d2b3920190daf1cb14a60871b16fd38bed42b857a3182bc621f4996}
arch=$(docker version --format '{{.Server.Arch}}')
client_binary=${BENCH_CLIENT_BINARY:-}
if [[ -n $client_binary && $client_binary != /* ]]; then
    client_binary=$PWD/$client_binary
fi
server_image=${BENCH_SERVER_IMAGE:-}
if [[ -z $server_image ]]; then
    built_revision=
    if [[ $tree = clean ]]; then
        built_revision=$revision
    fi
    docker build --iidfile "$work/image" --label "org.opencontainers.image.revision=$built_revision" \
        "$repo" > "$output/build.log" 2>&1 || {
        cat "$output/build.log" >&2
        exit 1
    }
    server_image=$(cat "$work/image")
fi
server_image=$(docker image inspect "$server_image" --format '{{.Id}}')
server_revision=$(docker image inspect "$server_image" --format '{{with .Config.Labels}}{{index . "org.opencontainers.image.revision"}}{{end}}')
backend=$(docker image inspect "$server_image" --format '{{with .Config.Labels}}{{index . "io.github.anaregdesign.flashlight.backend"}}{{end}}')
if [[ $backend != hitch-sdk ]]; then
    echo 'Benchmark requires a Hitch-backed Flashlight image.' >&2
    exit 2
fi
fixture_image=$server_image

mkdir -m 755 "$work/bin" "$work/gate"
(
    cd -- "$repo"
    printf 'metadata_version=3\nbackend=%s\nrunner_revision=%s\nrunner_tree=%s\n' "$backend" "$revision" "$tree"
    printf 'host_platform=%s\n' "$(uname -smr)"
    cpu=
    case $(uname -s) in
        Darwin) cpu=$(sysctl -n machdep.cpu.brand_string) ;;
        Linux) cpu=$(awk -F ': *' '/^model name[[:space:]]*:/ { print $2; exit }' /proc/cpuinfo) ;;
    esac
    printf 'host_cpu=%s\n' "${cpu:-unknown}"
    docker info --format 'docker_environment={{.ServerVersion}} {{.OSType}}/{{.Architecture}} kernel={{.KernelVersion}} cpus={{.NCPU}} memory_bytes={{.MemTotal}} driver={{.Driver}} cgroups={{.CgroupVersion}}'
    printf 'server_image=%s\nserver_revision=%s\n' "$server_image" "$server_revision"
    printf 'server_cpus=%s\nclient_cpus=%s\nmax_in_flight=%s\n' "$server_cpus" "$client_cpus" "$max_in_flight"
    printf 'hitch_image_ref=%s\nhitch_store_cpus=%s\nhitch_seeds=%s\nhitch_splits=%s\nhitch_keyspace=%s\nhitch_operation_timeout=%s\nindexes=%s\n' \
        "$fixture_hitch_image" "$fixture_store_cpus" "$fixture_seeds" "$fixture_splits" "$fixture_keyspace" "$fixture_timeout" "$indexes"
    python3 -c 'import json, sys; print("workload_arguments=" + json.dumps(sys.argv[1:]))' "$scenario" "$@"
    built_client="$work/bin/flashlight-bench"
    if [[ -n $client_binary ]]; then
        cp -- "$client_binary" "$built_client"
    else
        GOFLAGS= GOWORK="$repo/go.work" CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
            go build -mod=readonly -trimpath -buildvcs=true -o "$built_client" ./sdks/go/cmd/flashlight-bench
    fi
    go version -m "$built_client" > "$output/client-build.txt"
    if [[ -n $client_binary ]]; then
        awk 'BEGIN { rev = "unknown"; modified = "unknown" }
            $1 == "build" && $2 ~ /^vcs\.revision=/ { rev = substr($2, 14) }
            $1 == "build" && $2 ~ /^vcs\.modified=/ { modified = substr($2, 14) }
            END { print "client_revision=" rev; print "client_modified=" modified }' "$output/client-build.txt"
    else
        # Go omits VCS stamps in linked worktrees even with -buildvcs=true.
        if [[ $(git rev-parse HEAD) != "$revision" || $(git status --porcelain) != "$status" ]]; then
            echo 'The checkout changed while building the SDK benchmark.' >&2
            exit 1
        fi
        modified=false
        if [[ $tree = dirty ]]; then
            modified=true
        fi
        printf 'client_revision=%s\nclient_modified=%s\n' "$revision" "$modified"
    fi
    python3 -c 'import hashlib, pathlib, sys; print("client_sha256=" + hashlib.sha256(pathlib.Path(sys.argv[1]).read_bytes()).hexdigest())' "$built_client"
) > "$output/environment.txt"
chmod 755 "$work/bin/flashlight-bench"

fixture_credentials > "$output/credentials.log" 2>&1

cat > "$work/prometheus/prometheus.yml" <<'EOF'
scrape_configs:
  - job_name: flashlight
    scheme: https
    scrape_interval: 1s
    scrape_timeout: 900ms
    tls_config:
      ca_file: /bench/ca.pem
      cert_file: /bench/cert.pem
      key_file: /bench/key.pem
    static_configs:
      - targets: ["flashlight:8080"]
EOF
chmod 644 "$work/prometheus/prometheus.yml"

fixture_start_stores
{
    driver=$(docker volume inspect "$run-store-1" "$run-store-2" "$run-store-3" --format '{{.Driver}}' | paste -sd ',' -)
    images=$(docker inspect --type container "$run-store-1" "$run-store-2" "$run-store-3" --format '{{.Image}}' | paste -sd ',' -)
    gateway_ref=none
    gateway_image=none
    gateway_cpus=none
    if [[ $fixture_mode == gateway ]]; then
        gateway_ref=$fixture_gateway_image
        gateway_image=$(docker inspect --type container "$run-gateway" --format '{{.Image}}')
        gateway_cpus=$fixture_gateway_cpus
    fi
    printf 'hitch_mode=%s\nhitch_gateway_image_ref=%s\nhitch_gateway_image=%s\nhitch_gateway_cpus=%s\n' \
        "$fixture_mode" "$gateway_ref" "$gateway_image" "$gateway_cpus"
    printf 'volume_driver=%s\nhitch_images=%s\n' "$driver" "$images"
} >> "$output/environment.txt"
fixture_wait_for_uninitialized
fixture_init "$indexes" > "$output/init.log" 2>&1
fixture_start_server server --network-alias flashlight --cpus "$server_cpus" --env FLASHLIGHT_HTTP_MAX_IN_FLIGHT="$max_in_flight"
docker run --detach --name "$prometheus" --network "$network" --publish 127.0.0.1::9090 \
    --mount "type=bind,source=$work/prometheus,target=/bench,readonly" \
    "$prom_image" --config.file=/bench/prometheus.yml --storage.tsdb.path=/prometheus >/dev/null
docker inspect --type container "$prometheus" --format 'prometheus_image={{.Image}}' >> "$output/environment.txt"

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
fixture_wait_for_status "$server_url/readyz" 204
wait_for_ready "$prom_url/-/ready"

client_command=(docker run --rm --network "$network" --cpus "$client_cpus"
    --mount "type=bind,source=$work/bin,target=/bench-bin,readonly"
    --mount "type=bind,source=$work/document,target=/tls,readonly"
    --entrypoint /bench-bin/flashlight-bench)
client_flags=(-url https://flashlight:8080 -ca /tls/ca.pem -cert /tls/cert.pem -key /tls/key.pem -scenario "$scenario")

printf 'Seeding %s\n' "$scenario" >&2
"${client_command[@]}" "$server_image" "${client_flags[@]}" -setup-only "$@" \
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
touch "$output/complete"
