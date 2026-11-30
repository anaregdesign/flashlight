# Configuration

Flashlight reads settings from the process environment at startup. Run `flashlight` without arguments and set `FLASHLIGHT_OPERATION` to select an operation. The Go configuration schema lives in [`server/internal/config`](../server/internal/config).

Each operation reads the settings it uses. Omit optional values to use their default. An explicitly empty value is invalid. Text settings preserve their exact value and require at least one non-whitespace character. Durations use Go syntax such as `500ms`, `20s`, or `1m30s`. Byte sizes and counts are base-10 integers without unit suffixes. Lists use JSON arrays.

The Docker image sets `FLASHLIGHT_OPERATION=serve`, `FLASHLIGHT_DATA_DIR=/data/db`, and the listener, HTTP, and Tarp defaults shown below. Use Docker's `--env` or `--env-file` options before the image name to override a setting. Mount TLS files separately and give the container's UID and GID `65532` read access to them.

## Database and maintenance

`FLASHLIGHT_OPERATION` defaults to `serve`. Set it to one of the following values.

| Value | Behavior |
| --- | --- |
| `serve` | Open an existing database and serve the Document API and, when enabled, the Admin API. |
| `init` | Initialize a new database. |
| `backup` | Create a backup image from an existing database. |
| `verify-backup` | Verify a backup image and report its sequence and key count. |
| `restore` | Restore a backup image into a new database directory. |
| `compact` | Run full compaction against an existing database. |
| `index-create` | Create and build a secondary index. |
| `index-list` | List the database's ready indexes. |
| `index-rebuild` | Rebuild an existing secondary index. |
| `index-drop` | Drop an existing secondary index. |

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_DATA_DIR` | Required for a native process except `verify-backup`. `/data/db` in Docker. | Database directory. `init` and `restore` require a new path under an existing parent. `serve`, `backup`, `compact`, and index maintenance require an existing database. |
| `FLASHLIGHT_BACKUP_DIR` | Required for `backup`, `verify-backup`, and `restore`. | Backup image directory. `backup` creates the directory. `verify-backup` and `restore` read it. |
| `FLASHLIGHT_INDEX_COLLECTION` | Required for `index-create`, `index-rebuild`, and `index-drop`. | Collection that owns the index. |
| `FLASHLIGHT_INDEX_NAME` | Required for `index-create`, `index-rebuild`, and `index-drop`. | Secondary index name within that collection. |
| `FLASHLIGHT_INDEX_FIELDS` | Required for `index-create`. | JSON array of one to four ordered field descriptors with a `path` array and a `type`. See the [index examples](query.md#create-and-maintain-an-index). |

Stop the serving process before running maintenance that opens the same database. See the [operations runbook](operations.md) for backup, restore, and cutover.

## Listener and TLS

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_LISTEN_ADDR` | `127.0.0.1:8080` | TCP listen address and port. A listener outside numeric loopback requires TLS. |
| `FLASHLIGHT_TLS_CERT_FILE` | Unset | Path to the PEM server certificate chain. Set it together with the key file. |
| `FLASHLIGHT_TLS_KEY_FILE` | Unset | Path to the PEM private key for the server certificate. |
| `FLASHLIGHT_TLS_CLIENT_CA_FILE` | Unset | Path to a PEM CA bundle that trusts client certificates. Set it with the server certificate, server key, and Document API identities to enable mutual TLS. |
| `FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` | `[]` | JSON array of exact URI SAN strings authorized for the Document API. Mutual TLS requires at least one. |
| `FLASHLIGHT_TLS_METRICS_CLIENT_URIS` | `[]` | JSON array of exact URI SAN strings authorized to scrape `/metrics` with mutual TLS. An empty list disables scraping in mutual TLS mode. |

Keep all configured allowlists disjoint. Document and metrics identities can access the health probes. Use `[]` for an empty list. See the [mutual TLS setup](mutual-tls.md) for examples and certificate rotation.

## Admin API

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_ADMIN_DIR` | Unset | Existing writable directory for maintenance job records and verified backup generations. Set it together with at least one Admin client URI on a mutual TLS listener. |
| `FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS` | `[]` | JSON array of exact certificate URI SANs allowed to read the Admin API. |
| `FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS` | `[]` | JSON array of exact certificate URI SANs allowed to read the Admin API and start maintenance jobs. |

The Admin API is served on the same listener as the Document API. Set the Admin directory outside the database directory and give it a dedicated persistent mount. Production backups need an archive that remains available independently of the database host. Flashlight fails startup if the configured directory cannot be opened. [Admin API setup](admin.md#enable-the-service)

## HTTP limits and deadlines

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT` | `5s` | Maximum time to read request headers, capped by the full request read timeout. |
| `FLASHLIGHT_HTTP_READ_TIMEOUT` | `15s` | Maximum time to read the entire HTTP request, including its body. |
| `FLASHLIGHT_HTTP_WRITE_TIMEOUT` | `30s` | Maximum time to write an HTTP response. |
| `FLASHLIGHT_HTTP_IDLE_TIMEOUT` | `60s` | Maximum time an idle keep-alive connection waits for its next request. |
| `FLASHLIGHT_HTTP_REQUEST_TIMEOUT` | `20s` | Deadline for an admitted RPC request. For the Document API it includes time waiting for the storage mutation lock and cancellable work. Accepted maintenance jobs have their own lifecycle. |
| `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT` | `10s` | Time allowed for HTTP requests to drain after shutdown or a storage fence. Allow additional time for closing the database when setting the supervisor's stop grace period. |
| `FLASHLIGHT_HTTP_MAX_IN_FLIGHT` | `32` | Maximum number of concurrent requests admitted per API. The Document and Admin APIs have separate admission pools. |
| `FLASHLIGHT_HTTP_MAX_HEADER_BYTES` | `1048576` (1 MiB) | Go HTTP parser's header size limit in bytes. The parser applies protocol and buffering allowances. |

Durations, header bytes, and in-flight count must be positive. The header size can be at most `2147483647` bytes. The 4 MiB encoded RPC message cap, document and page limits, and index limits remain part of the [API and storage contract](database-design.md).

## Tarp storage options

These settings apply when serving and when a maintenance operation opens, creates, or restores a database. `verify-backup` reads the backup image independently. Use the same settings when maintaining an existing deployment.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES` | `134217728` (128 MiB) | B+tree working-memory budget shared by the foreground index and its maintenance workspaces. |
| `FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES` | `134217728` (128 MiB) | Logical value cache budget. The key, value, and cache metadata for each live record must fit within it. |
| `FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES` | `268435456` (256 MiB) | Approximate size target for new DATA segments. Tarp can raise the effective target enough to fit a maximum-size record and segment header. Monitor total disk usage separately. |
| `FLASHLIGHT_TARP_READ_FILE_HANDLES` | `256` | Maximum number of reusable DATA handles in Tarp's read pool. Account for other open files when setting the process descriptor limit. |

Each byte size must be at least `1048576` (1 MiB). The handle count must be positive.

## Offline backup script

Run `ops/offline-backup.sh` with these settings in the host process environment. The script checks that the selected container runs the `serve` operation with `FLASHLIGHT_DATA_DIR=/data/db` and mounts the root of a named volume at `/data` without overlays. It passes the running container's Tarp settings to the backup job. See [scheduled off-host backup](operations.md#scheduled-off-host-backup) for an invocation and a cron example.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_BACKUP_SERVER_CONTAINER` | Required | Persistent Docker container name or ID for the running Server. |
| `FLASHLIGHT_BACKUP_ARCHIVE_MOUNT` | Required | Absolute path of the mounted archive filesystem that receives backup generations. |
| `FLASHLIGHT_BACKUP_TEXTFILE_DIR` | Required | Absolute path of the existing node_exporter textfile collector directory. |
| `FLASHLIGHT_BACKUP_STOP_TIMEOUT_SECONDS` | `30` | Number of seconds Docker waits for the Server to stop, from `1` to `2147483647`. Allow enough time for HTTP drain and database close. |
