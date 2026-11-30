#!/bin/bash
set -euo pipefail

if [[ $# != 3 ]]; then
    printf 'Usage: %s SERVER_CONTAINER ARCHIVE_MOUNT NODE_EXPORTER_TEXTFILE_DIR\n' "$0" >&2
    exit 2
fi

server=$1
archive_mount=$2
textfile_dir=$3
[[ $archive_mount == /* && $textfile_dir == /* ]]
mountpoint -q "$archive_mount"
[[ -d "$textfile_dir" ]]

# Operators must serialize other maintenance on this Server with the backup job.
exec 9>"/run/lock/flashlight-offline-backup.lock"
flock -n 9

[[ $(docker inspect --format '{{.State.Running}} {{.HostConfig.AutoRemove}}' "$server") == 'true false' ]]
volume=$(docker inspect --format '{{range .Mounts}}{{if and (eq .Destination "/data") (eq .Type "volume")}}{{.Name}}{{end}}{{end}}' "$server")
[[ -n "$volume" ]]
image=$(docker inspect --format '{{.Image}}' "$server")
image_ref=$(docker inspect --format '{{.Config.Image}}' "$server")

generation=$(mktemp -d "$archive_mount/flashlight-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXXXX")
chown 65532:65532 "$generation"
restart_needed=0
metric_tmp=

finish() {
    local status=$?
    if [[ $restart_needed == 1 ]]; then
        docker start "$server" >/dev/null || status=1
    fi
    if [[ -n "$metric_tmp" ]]; then
        rm -f -- "$metric_tmp"
    fi
    exit "$status"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

restart_needed=1
docker stop --time 30 "$server" >/dev/null
[[ $(docker inspect --format '{{.State.ExitCode}}' "$server") == 0 ]]
cutoff=$(date -u +%s)

docker run --rm --mount "type=volume,source=$volume,target=/data" \
    --mount "type=bind,source=$generation,target=/archive" "$image" \
    backup -data /data/db -backup /archive/image

docker start "$server" >/dev/null
restart_needed=0

verification=$(docker run --rm --mount "type=bind,source=$generation,target=/archive,readonly" "$image" \
    verify-backup -backup /archive/image)
sequence=$(awk '/^verified backup at sequence [0-9]+ / {print $5}' <<<"$verification")
[[ $sequence =~ ^[0-9]+$ ]]
verified=$(date -u +%s)
printf 'cutoff_unix_seconds=%s\nverified_unix_seconds=%s\ncommitted_sequence=%s\nimage_ref=%s\nimage_id=%s\n' \
    "$cutoff" "$verified" "$sequence" "$image_ref" "$image" >"$generation/verified"

metric_tmp=$(mktemp "$textfile_dir/.flashlight_backup.XXXXXXXX")
printf 'flashlight_backup_last_verified_cutoff_timestamp_seconds %s\nflashlight_backup_last_verified_timestamp_seconds %s\n' \
    "$cutoff" "$verified" >"$metric_tmp"
chmod 644 "$metric_tmp"
mv -f -- "$metric_tmp" "$textfile_dir/flashlight_backup.prom"
metric_tmp=
printf '%s verified at sequence %s\n' "$generation" "$sequence"
