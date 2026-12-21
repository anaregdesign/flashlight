#!/usr/bin/env bash
# Before publishing new versions, stage their exact source in an isolated
# file proxy. Released versions always use normal Go checksum verification.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
work=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-modules.XXXXXXXX")
trap 'chmod -R u+w "$work" && rm -rf -- "$work"' EXIT
tidy=false
if [[ ${1:-} == --tidy ]]; then tidy=true; shift; fi
[[ $# == 0 ]] || exit 2

stage() {
    local dir=$1 module="github.com/anaregdesign/flashlight/$1" version proxy
    version=$(awk -v name="$module" '$1 == name {print $2}' server/go.mod)
    [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
    if git show-ref --verify --quiet "refs/tags/$dir/$version"; then return; fi
    if [[ $(git rev-parse --is-shallow-repository) == true ]]; then
        echo "Fetch tags before checking $dir/$version" >&2
        exit 1
    fi
    echo "Staging $dir/$version"
    proxy="$work/proxy/$module/@v"
    mkdir -p "$proxy"
    cp "$dir/go.mod" "$proxy/$version.mod"
    printf '%s\n' "$version" > "$proxy/list"
    printf '{"Version":"%s","Time":"%s"}\n' "$version" "$(git log -1 --format=%cI)" > "$proxy/$version.info"
    python3 - "$dir" "$module@$version" "$proxy/$version.zip" <<'PY'
from pathlib import Path
import subprocess, sys, zipfile

source, module, target = sys.argv[1:]
files = subprocess.check_output(["git", "ls-files", "-z", "--cached", "--others",
                                 "--exclude-standard", "--", source])
with zipfile.ZipFile(target, "w") as archive:
    for name in files.decode().split("\0"):
        if not name or not Path(name).is_file():
            continue
        path = Path(name).relative_to(source)
        if any(p != Path(".") and (source / p / "go.mod").is_file() for p in path.parents):
            continue
        archive.write(name, f"{module}/{path}")
    # GitHub submodules inherit the top-level license in Go's module zip.
    if not (Path(source) / "LICENSE").exists():
        archive.write("LICENSE", f"{module}/LICENSE")
PY
    export GOMODCACHE="$work/cache" GOFLAGS="-modcacherw"
    export GONOSUMDB="${GONOSUMDB:+$GONOSUMDB,}$module"
    export GOPROXY="file://$work/proxy,https://proxy.golang.org,direct"
    # Only the prepublication hashes of this untagged module may change.
    if $tidy; then
        for sum in sdks/go/go.sum sdks/go/direct/go.sum server/go.sum; do
            awk -v name="$module" -v v="$version" '$1!=name || ($2!=v && $2!=v"/go.mod")' "$sum" > "$work/new.sum"
            mv "$work/new.sum" "$sum"
        done
    fi
}

check() {
    go vet "$@"
    go test -race -count=1 "$@"
    go build "$@"
}

for dir in pb sdks/go sdks/go/direct server; do
    echo "Checking standalone $dir"
    (
        cd "$dir"
        export GOWORK=off
        if $tidy; then go mod tidy; exit; fi
        go mod tidy -diff
        go mod verify
        go list -m -f '{{.Path}}' all > "$work/modules"
        if [[ "$dir" == sdks/go ]] && grep -E '^github.com/anaregdesign/(hitch/|flashlight/sdks/go/direct)' "$work/modules"; then
            echo 'Unexpected heavyweight dependency in the common SDK' >&2
            exit 1
        fi
        if [[ "$dir" == sdks/go* ]] && grep -Fx 'github.com/anaregdesign/flashlight/server' "$work/modules"; then
            echo 'The SDK must be independent of the Server' >&2
            exit 1
        fi
        check ./...
    )
    if [[ "$dir" != server ]]; then stage "$dir"; fi
done
if ! $tidy; then
    echo 'Checking workspace'
    export GOWORK="$PWD/go.work"
    check ./pb/... ./sdks/go/... ./sdks/go/direct/... ./server/...
fi
