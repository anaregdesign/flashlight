# Configuration

Flashlight reads settings from the process environment at startup. Run the Server, probe, and recovery tools without command-line arguments. The Go configuration schema lives in [`server/internal/config`](../server/internal/config).

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Environment settings, defaults, and command behavior can change. Use the configuration reference for the image or binary you run.

Each binary reads the settings it uses. Omit optional values to use their default. An explicitly empty value is invalid. Text settings preserve their exact value and require at least one non-whitespace character. Durations use Go syntax such as `500ms`, `20s`, or `1m30s`. Byte sizes and counts are base-10 integers without unit suffixes. Lists use JSON arrays.

The Docker image starts `flashlight` by default and sets `FLASHLIGHT_DATA_DIR=/data/db` and the listener, HTTP, and Tarp defaults shown below. Use Docker's `--env` or `--env-file` options before the image name to override a setting. Mount TLS files separately and give the container's UID and GID `65532` read access to them.

## Database and recovery tools

| Binary | Behavior |
| --- | --- |
| `flashlight` | Open an existing database and serve the Document API and, when enabled, the Admin API. |
| `flashlight-init` | Initialize a new database. |
| `flashlight-verify-backup` | Verify a backup image and report its sequence and storage key count. |
| `flashlight-restore` | Restore a backup image into a new database directory. |
| `flashlight-list-indexes` | Print the ready catalog from a database whose Server is stopped. |

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_DATA_DIR` | `/data/db` in Docker. Required natively by the Server, initializer, restore tool, and index lister. | Database directory. Initialize or restore to a new path under an existing parent. The Server and `flashlight-list-indexes` open an existing database. |
| `FLASHLIGHT_BACKUP_DIR` | Required for `flashlight-verify-backup` and `flashlight-restore`. | Directory containing the existing backup image. |

Use `docker run --entrypoint /usr/local/bin/flashlight-init` to select the initializer within the same image. Use the corresponding binary path for other recovery tools. Use the Admin API for backup, compaction, and secondary index changes. [Operations runbook](operations.md)

## Listener and TLS

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_LISTEN_ADDR` | `127.0.0.1:8080` | TCP listen address and port. A listener outside numeric loopback requires TLS. |
| `FLASHLIGHT_TLS_CERT_FILE` | Unset | Path to the PEM server certificate chain. Set it together with the key file. |
| `FLASHLIGHT_TLS_KEY_FILE` | Unset | Path to the PEM private key for the server certificate. |
| `FLASHLIGHT_TLS_CLIENT_CA_FILE` | Unset | Path to a PEM CA bundle that trusts client certificates. Set it with the server certificate, server key, and Document API identities to enable mutual TLS. |
| `FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` | `[]` | JSON array of exact URI SAN strings authorized for the Document API. Mutual TLS requires at least one. |
| `FLASHLIGHT_TLS_METRICS_CLIENT_URIS` | `[]` | JSON array of exact URI SAN strings authorized to scrape `/metrics` with mutual TLS. An empty list disables scraping in mutual TLS mode. |
| `FLASHLIGHT_TLS_PROBE_CLIENT_URIS` | `[]` | JSON array of exact URI SAN strings authorized only for `/readyz` and `/livez` with mutual TLS. |

Keep all configured allowlists disjoint. Document and metrics identities can also access the health probes. Use `[]` for an empty list. Flashlight checks the configured TLS files every five seconds. A valid update applies to new handshakes. Restart the Server to change settings such as the file paths or URI allowlists. [Mutual TLS setup and rotation](mutual-tls.md)

## HTTPS readiness probe

Run `flashlight-probe` from the host or as `/usr/local/bin/flashlight-probe` inside the image. It requires all four settings, uses a two-second request timeout, and exits successfully only after a verified mTLS HTTPS response with status 204.

| Variable | Meaning |
| --- | --- |
| `FLASHLIGHT_PROBE_URL` | Full HTTPS URL ending in `/readyz`. The server certificate must cover the URL hostname or IP address. |
| `FLASHLIGHT_PROBE_CA_FILE` | PEM CA bundle to verify the server certificate. |
| `FLASHLIGHT_PROBE_CERT_FILE` | PEM probe client certificate chain. |
| `FLASHLIGHT_PROBE_KEY_FILE` | PEM private key for the probe client. |

Use a dedicated health-only client identity for the probe. [Docker Compose and Kubernetes examples](mutual-tls.md)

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

These settings apply to the Server, `flashlight-init`, `flashlight-restore`, and `flashlight-list-indexes`. Use the deployment's Tarp settings when restoring or inspecting its database.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES` | `134217728` (128 MiB) | B+tree working-memory budget shared by the foreground index and its maintenance workspaces. |
| `FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES` | `134217728` (128 MiB) | Logical value cache budget. The key, value, and cache metadata for each live record must fit within it. |
| `FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES` | `268435456` (256 MiB) | Target for new DATA segments and upper bound for a Tarp atomic batch including segment framing. The minimum is `16777216` (16 MiB), enough for an `Apply` batch that rewrites 32 maximum-size documents and updates their ready and unpublished index entries. Monitor total disk usage separately. |
| `FLASHLIGHT_TARP_READ_FILE_HANDLES` | `256` | Maximum number of reusable DATA handles in Tarp's read pool. Account for other open files when setting the process descriptor limit. |

Each memory budget must be at least `1048576` (1 MiB). The handle count must be positive.
