#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
sdk=$PWD
export GOWORK="$(go env GOWORK)"
consumer=$(mktemp -d)
trap 'rm -rf -- "$consumer"' EXIT
if [[ $# == 0 ]]; then
    npm pack --pack-destination "$consumer"
    package=("$consumer"/*.tgz)
else
    package=("$1")
fi
mkdir "$consumer/test"
cp test/{fixture.go,client.test.mjs,consumer.ts} "$consumer/test/"
cd "$consumer"
printf '%s\n' '{"private":true,"type":"module"}' > package.json
npm install --no-audit --no-fund --ignore-scripts "${package[@]}"
"$sdk/node_modules/.bin/tsc" --target es2023 --module nodenext --strict --noEmit test/consumer.ts
node --test test/client.test.mjs
bun test ./test/client.test.mjs
