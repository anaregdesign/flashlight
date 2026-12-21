#!/usr/bin/env bash
# Build the live public consumer outside the repository workspace.
set -euo pipefail
repo=$(cd -- "$(dirname -- "$0")/.." && pwd)
dir=$(mktemp -d)
trap 'rm -rf -- "$dir"' EXIT
export GOWORK=off
cp "$repo/scripts/hosting/consumer_test.go" "$dir/"
cp "$repo/server/go.mod" "$repo/server/go.sum" "$dir/"
go -C "$dir" mod edit -module example.org/flashlight-host -require github.com/anaregdesign/flashlight/server@v0.17.0
for module in server pb sdks/go sdks/go/direct; do
    go -C "$dir" mod edit -replace "github.com/anaregdesign/flashlight/$module=$repo/$module"
done
go -C "$dir" mod tidy
go -C "$dir" test -c -o "$1" .
