#!/usr/bin/env bash
# Build the live public consumer outside the repository workspace.
set -euo pipefail
repo=$(cd -- "$(dirname -- "$0")/.." && pwd)
dir=$(mktemp -d)
trap 'rm -rf -- "$dir"' EXIT
export GOWORK=off
cp "$repo/scripts/hosting/consumer_test.go" "$dir/"
module=github.com/anaregdesign/flashlight/server
if [[ -n ${FLASHLIGHT_HOST_VERSION:-} ]]; then
    go -C "$dir" mod init example.org/flashlight-host
    go -C "$dir" get "$module/hosting@$FLASHLIGHT_HOST_VERSION"
else
    cp "$repo/server/go.mod" "$repo/server/go.sum" "$dir/"
    go -C "$dir" mod edit -module example.org/flashlight-host -require "$module@v0.18.0"
    for name in server pb sdks/go sdks/go/direct; do
        go -C "$dir" mod edit -replace "github.com/anaregdesign/flashlight/$name=$repo/$name"
    done
fi
go -C "$dir" mod tidy
if [[ -n ${FLASHLIGHT_HOST_VERSION:-} ]]; then
    go -C "$dir" mod verify
    test "$(go -C "$dir" list -m -f '{{.Version}}' "$module")" = "$FLASHLIGHT_HOST_VERSION"
    test -z "$(go -C "$dir" list -m -f '{{if .Replace}}{{.Path}}{{end}}' all)"
fi
go -C "$dir" test -mod=readonly -c -o "$1" .
