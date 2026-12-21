#!/bin/sh
# Introduce faults in a disposable project, leaving the real build intact.
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp *.lean lakefile.toml lake-manifest.json lean-toolchain "$tmp/"
cd "$tmp"
reject() {
    if lake env lean -DwarningAsError=true Verify.lean > audit.log 2>&1 ||
        ! grep -Fq "$1" audit.log; then
        cat audit.log >&2
        echo "Expected proof audit failure: $1" >&2
        exit 1
    fi
    echo "Detected $1"
}
echo 'theorem auditUnlinked : False := by contradiction' > Forgotten.lean
lake build
reject 'Unverified model source Forgotten'
rm Forgotten.lean
cp Watch.lean Watch.orig
printf '\naxiom auditFalse : False\ntheorem auditImpossible : False := auditFalse\n' >> Watch.lean
lake build Watch
reject 'Unexpected axiom auditFalse'
mv Watch.orig Watch.lean
printf '\nset_option warningAsError false in\ntheorem auditPlaceholder : False := sorryAx False true\n' >> Watch.lean
lake build Watch
reject 'Unexpected axiom sorryAx'
