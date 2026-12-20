#!/usr/bin/env bash
# Disposable 24-hour credentials for a single flashlight-hitch test release.
set -euo pipefail
umask 077
unset CDPATH

if (( $# < 3 || $# > 4 )); then
    echo "usage: $0 RELEASE NAMESPACE NEW_DIRECTORY [CLUSTER_DOMAIN]" >&2
    exit 2
fi
release=$1
namespace=$2
domain=${4-cluster.local}
label='[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
service="$namespace.svc.$domain"
peer="$release-peer.$service"
store="$release-store-1-0.$peer"
if [[ ! $release =~ ^[a-z]([a-z0-9-]{0,51}[a-z0-9])?$ ||
      ! $namespace =~ ^$label$ || ! $domain =~ ^$label(\.$label)*$ ||
      ${#store} -gt 253 ]]; then
    echo "invalid release name, namespace or cluster domain for Store DNS" >&2
    exit 2
fi

mkdir -- "$3"
cd -- "$3"
trap 'rm -f -- issuer.key issuer.pem leaf.csr' EXIT
serial=1

create_ca() {
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 -days 1 \
        -config /dev/null -subj "/CN=$1 test CA" -keyout issuer.key -out issuer.pem \
        -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign'
}

issue_leaf() {
    local role=$1 usage=$2 sans=$3
    mkdir "$role"
    cp issuer.pem "$role/ca.pem"
    openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 \
        -config /dev/null -subj "/CN=$role" -keyout "$role/key.pem" -out leaf.csr
    openssl x509 -req -in leaf.csr -CA issuer.pem -CAkey issuer.key -set_serial "$serial" \
        -sha256 -days 1 -out "$role/cert.pem" -extfile /dev/stdin <<EOF
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=$usage
subjectAltName=$sans
EOF
    serial=$((serial + 1))
}

create_ca Hitch
for id in 1 2 3; do
    issue_leaf "store-$id" serverAuth,clientAuth "DNS:$release-store-$id-0.$peer,URI:hitch://store/$id"
done
issue_leaf coordinator clientAuth URI:hitch://coordinator/flashlight
issue_leaf client clientAuth URI:hitch://client/flashlight
issue_leaf gateway serverAuth "DNS:$release-gateway.$service,URI:hitch://gateway/$release"
openssl rand -out signing-key 32

create_ca Flashlight
issue_leaf server serverAuth "DNS:$release.$service,IP:127.0.0.1"
issue_leaf probe clientAuth URI:spiffe://flashlight.test/probe
issue_leaf document clientAuth URI:spiffe://flashlight.test/document
