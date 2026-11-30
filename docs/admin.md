# Admin API

Flashlight serves `flashlight.admin.v1.AdminService` over ConnectRPC on the same listener as the Document API. The Admin API is disabled by default. Enable it with mutual TLS, a dedicated archive directory, and at least one Admin role. [Protobuf contract](../pb/proto/flashlight/admin/v1/admin.proto)

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Admin RPCs, operation records, and backup formats can change. Use the Admin client and recovery tools for the running release.

## Enable the service

Configure the server TLS certificate and key, the client CA bundle, and the Document API allowlist. Add Admin reader or operator allowlists as JSON arrays of exact certificate URI SANs. Keep the Document, metrics, probe, Admin reader, and Admin operator allowlists disjoint. Issue a separate client certificate with one role URI for each identity and use a private network for the listener. Rotate Admin client credentials through the deployment PKI. [Mutual TLS setup and rotation](mutual-tls.md)

Mount a persistent archive filesystem with directory sync, atomic rename, and exclusive locking support. Place it in a failure domain independent of the database host. Give container UID and GID `65532` access to write its dedicated directory. The image prepares `/admin` as a mount point. The configured directory must already exist, and its resolved path must be separate from the database directory. An explicitly enabled Admin API that cannot open its directory prevents Server startup. [Configuration reference](configuration.md#admin-api)

Use an initialized data volume and issue the server a certificate valid for `localhost` when trying this bind address. Put the Server's TLS files in `./tls` and reserve the archive directory for one Flashlight instance.

```sh
image=flashlight:local
archive=/srv/flashlight-admin

docker run -d --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount "type=bind,source=$archive,target=/admin" \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/server-key.pem \
  --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/client-ca.pem \
  --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://example.internal/services/orders"]' \
  --env 'FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS=["spiffe://example.internal/admin/reader"]' \
  --env 'FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS=["spiffe://example.internal/admin/operator"]' \
  --env FLASHLIGHT_ADMIN_DIR=/admin \
  "$image"
```

## Inspect the service and run maintenance

| RPC | Roles | Use |
| --- | --- | --- |
| `GetServerStatus` | Reader, operator | Inspect the fence, filesystem space, write reserve, and automatic compaction state, including pending and pinned DATA. |
| `ListIndexes` | Reader, operator | Inspect ready index definitions while the Server is running. Use `flashlight-list-indexes` on an offline database. |
| `GetOperation`, `ListOperations` | Reader, operator | Inspect the accepted job, operator URI, timestamps, result, and error classification. |
| `ListBackups` | Reader, operator | Find verified generations still present on the archive filesystem and check their committed sequence and verification time. |
| `StartBackup` | Operator | Take a consistent cut through the running Server's DB handle and verify the archived image. |
| `StartBackupVerification` | Operator | Recheck a known backup by ID. |
| `StartCompaction` | Operator | Request a key-ordered full checkpoint against the running Server's DB handle. |
| `StartIndexCreation` | Operator | Build and publish a compound secondary index from an index definition. |
| `StartIndexRebuild` | Operator | Build a replacement generation while keeping the existing index queryable. |
| `StartIndexDrop` | Operator | Remove the index from the ready catalog and reclaim its obsolete entries. |

The list RPCs return a continuation token while more results are available. Keep paging through an empty backup page if it still has a continuation token, since the archive retention policy may already have removed some generations.

Use the operator certificate and key to start a backup. This example uses `jq` to extract the returned operation ID. Use a distinct request ID for each new maintenance request.

```sh
admin_url=https://localhost:8080/flashlight.admin.v1.AdminService
admin_rpc() {
  curl --fail-with-body -sS --cacert ./server-ca.pem \
    --cert ./operator.pem --key ./operator-key.pem \
    -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' \
    "$admin_url/$1" --data "$2"
}

admin_rpc GetServerStatus '{}'
response=$(admin_rpc StartBackup '{"requestId":"daily-backup-2026-11-30"}')
operation_id=$(printf '%s\n' "$response" | jq -er '.operation.id')
admin_rpc GetOperation "$(jq -nc --arg id "$operation_id" '{operationId: $id}')"
```

Poll `GetOperation` until it reports a terminal state. Use `operation.backupId` as the target for `StartBackupVerification` with a new `requestId`. The Go client is generated in `github.com/anaregdesign/flashlight/pb/flashlight/admin/v1/adminv1connect`. [Protobuf contract](../pb/proto/flashlight/admin/v1/admin.proto)

Flashlight records a job before running it and admits one maintenance job at a time. If a response is lost, repeat the same request with the same operator URI, request ID, and input to recover the original operation. A changed input under the same operator and request ID returns `ALREADY_EXISTS`. Starting a new job while another is active returns `RESOURCE_EXHAUSTED`. Cancellation or a request deadline before journal publication starts leaves the job unrecorded. Once journal publication starts, a lost response can leave admission uncertain. Accepted jobs continue independently of the request.

An operation becomes `OPERATION_STATE_INTERRUPTED` when a definitive result is unavailable or could not be durably recorded. This can happen while the Server is running or when it restarts with an unfinished operation record. Inspect the recorded error and storage state before scheduling new work. For an uncertain backup publication, verify the known generation before treating it as recoverable. A terminal result with `committed_with_error` indicates that the operation took effect and hit a later error.

Index jobs record the target in `operation.index`. `StartIndexCreation` rejects duplicate paths and paths that are ancestors of other indexed fields with `INVALID_ARGUMENT` before it accepts a job. A creation job can fail with `index_exists`, `index_limit`, or `index_incompatible`. Rebuild and drop can fail with `index_not_found`. If an existing index has overlapping paths, rebuilding it reports `index_incompatible`. Drop it and create a new index with distinct, non-overlapping paths. On an interrupted or uncertain index job, check `ListIndexes` to determine which definition is available before deciding whether to retry. [Index requests and publication behavior](query.md#create-and-maintain-an-index)

Tarp's incremental compaction handles routine reclamation. Before staging a full checkpoint, the compaction job checks the estimated space for rewritten DATA against available space and the write reserve. The backup job samples source and archive headroom before copying. Allow additional space for parity, metadata, verification scratch, quotas, and foreground growth. Measure backup duration, application write p99, and pinned bytes before scheduling either job. Compaction reports logical file bytes unlinked and pinned DATA at the end of the operation. Use the filesystem's free-space measurement for capacity planning. [Tarp maintenance behavior](https://github.com/anaregdesign/tarp/blob/v0.17.0/docs/durability.md#maintenance-capacity-and-backup)

## Retain and restore a backup

Record the backup ID, committed sequence, and the exact Server image tag or digest used to create it. The verified image is at `/admin/backups/<backup_id>` when `FLASHLIGHT_ADMIN_DIR=/admin`. The operation record is at `/admin/operations/<operation_id>.json`. Backup creation time records when the job was accepted. The committed sequence identifies the captured version, and the verification timestamp records the successful check.

Keep selected generations immutable and retain the operation records for audit and retry lookups. Ensure recovery operators can read the archive and its catalog while the source Server is unavailable. Before pruning a generation, confirm a separately stored copy has been independently verified, stop the Server, and confirm the generation is idle. [Backup scheduling](operations.md#scheduled-off-host-backup)

From the recovery environment, use the archived operation records to list available candidates, even while the source Server is stopped. The columns contain the backup ID and last verification time. Choose the desired recovery point and verify its image before restoring it.

```sh
archive=/srv/flashlight-admin
jq -rs '
  map(select(.version == 1) | .operation | select(.BackupID != null))
  | group_by(.BackupID)[] | max_by(.ID)
  | select(.State == "succeeded" and .Backup != null)
  | [.BackupID, .Backup.VerifiedAt] | @tsv
' "$archive"/operations/*.json |
  while IFS="$(printf '\t')" read -r backup_id verified_at; do
    if [ -d "$archive/backups/$backup_id" ]; then
      printf '%s\t%s\n' "$backup_id" "$verified_at"
    fi
  done
```

Run recovery from independent infrastructure with access to the archive. Select a verified generation, set `image` to its recorded Server image, and use a new volume for the restored database. The source archive is mounted read-only.

```sh
archive=/srv/flashlight-admin
backup_id=REPLACE_WITH_VERIFIED_BACKUP_ID
generation="$archive/backups/$backup_id"
docker volume create flashlight-restored

docker run --rm --entrypoint /usr/local/bin/flashlight-verify-backup \
  --mount "type=bind,source=$generation,target=/archive,readonly" \
  --env FLASHLIGHT_BACKUP_DIR=/archive \
  "$image"

docker run --rm --entrypoint /usr/local/bin/flashlight-restore \
  --mount "type=bind,source=$generation,target=/archive,readonly" \
  --mount type=volume,source=flashlight-restored,target=/data \
  --env FLASHLIGHT_BACKUP_DIR=/archive \
  "$image"
```

Compare the verified sequence with the operation's recorded sequence. Start a Server on the restored volume with traffic disabled and the Document API's TLS settings. Use the application or monitoring identity to confirm that `/readyz` returns `204`. Use an application identity for a bounded `Get` of a known document and compare its fields and timestamps with the backup cut. Run a representative `Query` through a restored index and confirm the results. For a drill, verify that known post-cut updates are absent. Reconcile external application state before redirecting traffic. [Restore drill and cutover](operations.md#restore-drill-and-cutover)
