#!/usr/bin/env bash
# Run only against a fresh local Docker-backed kind cluster.
set -euo pipefail

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
release=flashlight
namespace=chart-test
export KIND_EXPERIMENTAL_PROVIDER=docker
cluster="flashlight-$(openssl rand -hex 8)"
clusters=$(kind get clusters)
if grep -Fxq "$cluster" <<<"$clusters"; then
    echo "Cluster already exists: $cluster" >&2
    exit 1
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-kind.XXXXXXXX")
export KUBECONFIG="$work/kubeconfig"
unset HELM_KUBEAPISERVER HELM_KUBECONTEXT HELM_KUBETOKEN
forward_pid=

kube() {
    kubectl --context "kind-$cluster" --namespace "$namespace" "$@"
}

stop_forward() {
    if [[ -n "$forward_pid" ]]; then
        kill "$forward_pid" 2>/dev/null || true
        wait "$forward_pid" 2>/dev/null || true
        forward_pid=
    fi
}

cleanup() {
    local status=$?
    stop_forward
    if (( status != 0 )) && [[ -s "$KUBECONFIG" ]]; then
        kube get pods,pvc,jobs -o wide >&2 || true
        kube get events --sort-by=.lastTimestamp | tail -30 >&2 || true
        for i in 0 1; do
            kube logs "job/$release-init-$i" --all-containers --tail=30 --pod-running-timeout=2s >&2 || true
        done
        kube logs -l app.kubernetes.io/component=store --prefix --tail=10 >&2 || true
        kube logs "deployment/$release-gateway" --tail=30 >&2 || true
        kube logs "deployment/$release" --tail=30 >&2 || true
    fi
    kind delete cluster --name "$cluster" --kubeconfig "$KUBECONFIG" || status=1
    rm -rf -- "$work" || status=1
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

helm package "$here/flashlight-hitch" --destination "$work"
chart=("$work"/flashlight-hitch-*.tgz)
"$here/test-pki.sh" "$release" "$namespace" "$work/pki"
kind create cluster --name "$cluster" --kubeconfig "$KUBECONFIG" --wait 4m \
    --image kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5 --config=- <<'EOF'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
  - role: worker
  - role: worker
  - role: worker
EOF

kube create namespace "$namespace"
kube create secret generic "$release-cluster" --from-literal=incarnation="$(openssl rand -hex 16)"
kube create secret generic "$release-gateway-signing" --from-file="$work/pki/signing-key"
for role in store-1 store-2 store-3 coordinator client gateway server probe; do
    kube create secret generic "$release-$role-tls" --from-file="$work/pki/$role"
done
flags=(--kube-context "kind-$cluster" --namespace "$namespace" --wait --wait-for-jobs --timeout 6m
    --set-json 'databases=[{"name":"east"},{"name":"west"}]'
    --set-string 'server.documentClientURIs[0]=spiffe://flashlight.test/document'
    --set-string server.probeClientURI=spiffe://flashlight.test/probe)
helm install "$release" "${chart[0]}" "${flags[@]}"
for i in 0 1; do
    kube get "job/$release-init-$i" -o json | jq -e '.status.succeeded == 1'
done

start_forward() {
    : >"$work/forward.log"
    kubectl --context "kind-$cluster" --namespace "$namespace" port-forward \
        --address 127.0.0.1 "service/$release" :8080 >"$work/forward.log" 2>&1 &
    forward_pid=$!
    for ((i=0; i<100; i++)); do
        port=$(sed -n 's/^Forwarding from 127\.0\.0\.1:\([0-9]*\) -> .*/\1/p' "$work/forward.log")
        if [[ -n "$port" ]]; then return; fi
        kill -0 "$forward_pid" 2>/dev/null || break
        sleep 0.2
    done
    cat "$work/forward.log" >&2
    return 1
}

rpc() {
    local tls="$work/pki/$1" method=$2 payload=$3
    shift 3
    curl --disable --fail --silent --show-error --noproxy '*' --max-time 30 \
        --cacert "$tls/ca.pem" --cert "$tls/cert.pem" --key "$tls/key.pem" \
        --header 'Content-Type: application/json' --header 'Connect-Protocol-Version: 1' \
        --data "$payload" "$@" "https://127.0.0.1:$port/flashlight.v1.DocumentService/$method"
}

create_book() {
    local payload
    payload=$(jq -cn --arg database "$1" --arg id "$2" --arg title "$3" '{
        database: $database,
        batch: [{
            key: {collection: "books", id: $id},
            put: {body: {fields: {title: {stringValue: $title}}}},
            currentDocument: {exists: false}
        }]
    }') || return 1
    rpc document Apply "$payload" | jq -er '.updateTime'
}

east_get='{"database":"east","key":{"collection":"books","id":"one"}}'
west_get='{"database":"west","key":{"collection":"books","id":"one"}}'
gateway_get='{"database":"east","key":{"collection":"books","id":"two"}}'
gateway_update=
check_book() {
    rpc document Get "$1" | jq -e --arg update "$2" --arg title "$3" \
        '.document | .updateTime == $update and .fields.title.stringValue == $title'
}

read_back() {
    start_forward
    check_book "$east_get" "$east_update" "East Library"
    check_book "$west_get" "$west_update" "West Library"
    if [[ -n "$gateway_update" ]]; then
        check_book "$gateway_get" "$gateway_update" "Gateway Library"
    fi
    stop_forward
}

start_forward
# Both create-only requests target books/one on the same endpoint.
east_update=$(create_book east one "East Library")
west_update=$(create_book west one "West Library")
status=$(rpc probe Get "$east_get" --no-fail --output /dev/null --write-out '%{http_code}')
if [[ "$status" != 403 ]]; then
    echo "Expected Document access denial for the probe, got HTTP $status" >&2
    exit 1
fi
stop_forward
read_back

# Switch the data connection without reinitializing any database.
helm upgrade "$release" "${chart[0]}" "${flags[@]}" --set server.replicas=2,hitch.mode=gateway
kube rollout status "deployment/$release" --timeout=2m
kube get "deployment/$release-gateway" -o json | jq -e '.status.readyReplicas == 2'
kube get "deployment/$release" -o json | jq -e '
    .spec.template.spec as $pod |
    ([$pod.volumes[].secret.secretName] | index("flashlight-coordinator-tls") == null) and
    ([$pod.containers[0].env[].name] | index("FLASHLIGHT_HITCH_SEEDS") == null)'
kube get "deployment/$release" -o json | jq -e '.status.readyReplicas == 2'
kube get jobs -o json | jq -e '.items | length == 0'
kube get "networkpolicy/$release-gateway" -o json | jq -e '.spec.podSelector.matchLabels["hitch-route"] == "gateway"'
start_forward
gateway_update=$(create_book east two "Gateway Library")
stop_forward

# Replace both Gateways and read the same revisions after the switch back
# to Direct mode as well. No write is retried on a missing response.
kube rollout restart "deployment/$release-gateway"
kube rollout status "deployment/$release-gateway" --timeout=2m
read_back

helm uninstall "$release" --namespace "$namespace" --kube-context "kind-$cluster" --wait
kube get pvc -o json | jq -e '(.items | length) == 3 and all(.items[]; .status.phase == "Bound")'
helm install "$release" "${chart[0]}" "${flags[@]}" --set initialize=false
kube get jobs -o json | jq -e '.items | length == 0'
read_back
