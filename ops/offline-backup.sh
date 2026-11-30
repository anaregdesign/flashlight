#!/bin/bash
set -euo pipefail

if (( $# != 0 )); then
    printf 'Set the FLASHLIGHT_BACKUP_* environment variables and run %s without arguments.\n' "$0" >&2
    exit 2
fi

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

server_container=${FLASHLIGHT_BACKUP_SERVER_CONTAINER:?set the Server container name or ID}
archive_mount=${FLASHLIGHT_BACKUP_ARCHIVE_MOUNT:?set the archive mount point}
textfile_dir=${FLASHLIGHT_BACKUP_TEXTFILE_DIR:?set the node_exporter textfile directory}
stop_timeout=${FLASHLIGHT_BACKUP_STOP_TIMEOUT_SECONDS-30}
[[ $archive_mount == /* ]] && mountpoint -q "$archive_mount" \
    || fail 'FLASHLIGHT_BACKUP_ARCHIVE_MOUNT must be an absolute mount point'
[[ $textfile_dir == /* && -d $textfile_dir ]] \
    || fail 'FLASHLIGHT_BACKUP_TEXTFILE_DIR must be an existing absolute directory'
if ! [[ $stop_timeout =~ ^0*([1-9][0-9]{0,9})$ ]] || (( BASH_REMATCH[1] > 2147483647 )); then
    fail 'FLASHLIGHT_BACKUP_STOP_TIMEOUT_SECONDS must be a decimal integer from 1 to 2147483647'
fi
stop_timeout=${BASH_REMATCH[1]}

# Operators must serialize other maintenance on this Server with the backup job.
exec 9>"/run/lock/flashlight-offline-backup.lock"
flock -n 9

# Resolve the name once so a replacement container cannot be stopped or started
# as part of this backup. Match the serving path to the sidecar's volume layout.
server=$(docker container inspect --format '{{.Id}}' -- "$server_container")
[[ $(docker container inspect --format '{{.State.Running}} {{.HostConfig.AutoRemove}}' "$server") == 'true false' ]] \
    || fail 'backup requires a running container with automatic removal disabled'

# Quote each selected entry so a value containing a newline cannot add a
# setting. The expected literals and decimal strings need no unescaping.
container_env=$(docker container inspect --format '
{{- if and (eq .Path "/usr/local/bin/flashlight") (not .Args) -}}
    {{- range .Config.Env -}}
        {{- $name := index (split . "=") 0 -}}
        {{- if eq $name "FLASHLIGHT_OPERATION" "FLASHLIGHT_DATA_DIR" "FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES" "FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES" "FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES" "FLASHLIGHT_TARP_READ_FILE_HANDLES" -}}
            {{- printf "%q\n" . -}}
        {{- end -}}
    {{- end -}}
{{- end -}}' "$server")
backup_env=(
    --env FLASHLIGHT_OPERATION=backup
    --env FLASHLIGHT_DATA_DIR=/data/db
    --env FLASHLIGHT_BACKUP_DIR=/archive/image
)
declare -A seen_settings=()
server_data=
while IFS= read -r entry; do
    [[ -n $entry ]] || continue
    entry=${entry#\"}
    entry=${entry%\"}
    name=${entry%%=*}
    value=${entry#*=}
    [[ ! ${seen_settings[$name]+set} ]] || fail "backup requires a unique $name in the Server environment"
    seen_settings[$name]=1
    case $name in
        FLASHLIGHT_OPERATION)
            [[ $value == serve ]] || fail 'backup requires FLASHLIGHT_OPERATION=serve on the running container, or the default operation'
            ;;
        FLASHLIGHT_DATA_DIR)
            server_data=$value
            ;;
        *)
            [[ $value =~ ^[0-9]+$ && $value == *[1-9]* ]] || fail "backup requires a positive decimal value for $name"
            backup_env+=(--env "$entry")
            ;;
    esac
done <<<"$container_env"
[[ $server_data == /data/db ]] \
    || fail 'backup requires the Flashlight Server entrypoint with FLASHLIGHT_DATA_DIR=/data/db'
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
docker stop --time "$stop_timeout" "$server" >/dev/null
[[ $(docker container inspect --format '{{.State.ExitCode}}' "$server") == 0 ]]
cutoff=$(date -u +%s)

docker run --rm --mount "type=volume,source=$volume,target=/data" \
    --mount "type=bind,source=$generation,target=/archive" \
    "${backup_env[@]}" "$image"

docker start "$server" >/dev/null
restart_needed=0

verification=$(docker run --rm --mount "type=bind,source=$generation,target=/archive,readonly" \
    --env FLASHLIGHT_OPERATION=verify-backup \
    --env FLASHLIGHT_BACKUP_DIR=/archive/image "$image")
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
