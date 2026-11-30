#!/bin/bash
set -euo pipefail

if [[ $# != 3 ]]; then
    printf 'Usage: %s SERVER_CONTAINER ARCHIVE_MOUNT NODE_EXPORTER_TEXTFILE_DIR\n' "$0" >&2
    exit 2
fi

archive_mount=$2
textfile_dir=$3
[[ $archive_mount == /* && $textfile_dir == /* ]]
mountpoint -q "$archive_mount"
[[ -d "$textfile_dir" ]]

# Operators must serialize other maintenance on this Server with the backup job.
exec 9>"/run/lock/flashlight-offline-backup.lock"
flock -n 9

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

uses_reference_database() {
    local executable option directory= unused
    IFS= read -r -d '' executable || return 1
    [[ $executable == /usr/local/bin/flashlight ]] || return 1
    while IFS= read -r -d '' option; do
        case $option in
            -data|--data) IFS= read -r -d '' directory || return 1 ;;
            -data=*|--data=*) directory=${option#*=} ;;
            --) break ;;
            -*=*) ;;
            -*) IFS= read -r -d '' unused || return 1 ;;
            *) return 1 ;;
        esac
    done
    [[ $directory == /data/db ]]
}

# Resolve the name once so a replacement container cannot be stopped or started
# as part of this backup. Match the serving path to the sidecar's volume layout.
server=$(docker container inspect --format '{{.Id}}' -- "$1")
[[ $(docker container inspect --format '{{.State.Running}} {{.HostConfig.AutoRemove}}' "$server") == 'true false' ]] \
    || fail 'backup requires a running container with automatic removal disabled'
if ! docker container inspect --format '{{printf "%s%c" .Path 0}}{{range .Args}}{{printf "%s%c" . 0}}{{end}}' "$server" | uses_reference_database; then
    fail 'backup requires the Flashlight entrypoint serving -data /data/db'
fi
volume=$(docker container inspect --format '{{range .Mounts}}{{if and (eq .Destination "/data") (eq .Type "volume")}}{{.Name}}{{end}}{{end}}' "$server")
[[ -n "$volume" ]] || fail 'backup requires a named volume at /data'
subpath=$(docker container inspect --format '{{range .HostConfig.Mounts}}{{if and (eq .Target "/data") .VolumeOptions}}{{.VolumeOptions.Subpath}}{{end}}{{end}}' "$server")
[[ -z "$subpath" ]] || fail 'backup requires the root of the named volume at /data'
mount_targets=$(docker container inspect --format '{{range .Mounts}}{{if not (and (eq .Destination "/data") (eq .Type "volume"))}}{{println .Destination}}{{end}}{{end}}{{range $target, $_ := .HostConfig.Tmpfs}}{{println $target}}{{end}}' "$server")
while IFS= read -r target; do
    if [[ $target == /data || $target == /data/* ]]; then
        fail 'backup requires the /data volume to have no nested mounts'
    fi
done <<<"$mount_targets"
image=$(docker container inspect --format '{{.Image}}' "$server")
image_ref=$(docker container inspect --format '{{.Config.Image}}' "$server")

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
[[ $(docker container inspect --format '{{.State.ExitCode}}' "$server") == 0 ]]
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
verified_tmp=$(mktemp "$generation/.verified.XXXXXXXX")
printf 'cutoff_unix_seconds=%s\nverified_unix_seconds=%s\ncommitted_sequence=%s\nimage_ref=%s\nimage_id=%s\n' \
    "$cutoff" "$verified" "$sequence" "$image_ref" "$image" >"$verified_tmp"
chmod 644 "$verified_tmp"
mv -- "$verified_tmp" "$generation/verified"

metric_tmp=$(mktemp "$textfile_dir/.flashlight_backup.XXXXXXXX")
printf 'flashlight_backup_last_verified_cutoff_timestamp_seconds %s\nflashlight_backup_last_verified_timestamp_seconds %s\n' \
    "$cutoff" "$verified" >"$metric_tmp"
chmod 644 "$metric_tmp"
mv -f -- "$metric_tmp" "$textfile_dir/flashlight_backup.prom"
metric_tmp=
printf '%s verified at sequence %s\n' "$generation" "$sequence"
