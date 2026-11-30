# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC.

## Quick start with Docker

Build the image from an up-to-date checkout of `main`, initialize a named data volume once, and create a local TLS certificate for `localhost`. The TLS helper exports the public certificate for `curl` and keeps the private key inside its Docker volume.

```sh
docker build --tag flashlight:local .
image=flashlight:local
docker volume create flashlight-data
docker volume create flashlight-demo-tls
docker run --rm --mount type=volume,source=flashlight-data,target=/data \
  --env FLASHLIGHT_OPERATION=init "$image"

docker run --rm --mount type=volume,source=flashlight-demo-tls,target=/tls \
  alpine:3.24 sh -ec '
    apk add --no-cache openssl >/dev/null
    openssl req -x509 -newkey rsa:2048 -noenc -days 7 \
      -subj /CN=localhost -addext subjectAltName=DNS:localhost \
      -keyout /tls/key.pem -out /tls/cert.pem
    chown 65532:65532 /tls/key.pem
    chmod 0600 /tls/key.pem
    cat /tls/cert.pem
  ' > flashlight-demo-ca.pem

docker run -d --restart on-failure:5 --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount type=volume,source=flashlight-demo-tls,target=/tls,readonly \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/cert.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/key.pem \
  "$image"
```

The image sets `FLASHLIGHT_DATA_DIR=/data/db` and `FLASHLIGHT_OPERATION=serve`. Reuse the data volume when replacing the container. Pass environment variables to Docker with `--env` or `--env-file` before the image name and end each Flashlight invocation at the image name. Set `FLASHLIGHT_OPERATION` to select a maintenance operation. See the [configuration reference](docs/configuration.md) for all settings and the [mutual TLS setup](docs/mutual-tls.md) for authenticating applications and monitoring clients.

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `List` | Read one page of a collection in ID order. |
| `Query` | Read one page of matching documents in secondary index order. See [indexed queries](docs/query.md). |
| `Apply` | Check document revisions and commit conditional `Put` and `Delete` operations atomically. |

`Put` requires either `if_absent` to insert a document or `expected_revision` to replace it. `Delete` requires `expected_revision`. `Apply` returns fresh revisions for its `Put` operations in input order. The Go SDK also exposes single-operation `Put` and `Delete` methods that use `Apply`.

Use `CheckRevision` in an `Apply` batch when a mutation depends on an unchanged document. The check validates the expected revision without changing the document, its revision, or its secondary indexes. If a checked document is missing or its revision changed, the whole batch fails. This works across collections.

Go clients can import `github.com/anaregdesign/flashlight/sdk` or use the ConnectRPC bindings in `pb` directly. In Connect JSON requests, `jsonBody` contains base64-encoded JSON bytes. This example stores `{"active":true}` and reads it back.

```sh
curl --fail-with-body -sS --cacert ./flashlight-demo-ca.pem \
  https://localhost:8080/flashlight.v1.DocumentService/Apply \
  -H 'Content-Type: application/json' \
  --data '{"operations":[{"key":{"collection":"accounts","id":"example"},"put":{"jsonBody":"eyJhY3RpdmUiOnRydWV9","ifAbsent":{}}}]}'

curl --fail-with-body -sS --cacert ./flashlight-demo-ca.pem \
  https://localhost:8080/flashlight.v1.DocumentService/Get \
  -H 'Content-Type: application/json' \
  --data '{"key":{"collection":"accounts","id":"example"}}'
```

## Recover from an uncertain commit

A lost response, a deadline, or the `CommitOutcomeUnknown` detail on `UNAVAILABLE` can leave the result of `Apply` uncertain. Use `Get` to inspect the current documents before deciding how to proceed. If a revision changed, compute any new operation from the current state.

When storage requires recovery, the Server fences the handle, stops accepting new requests, and exits with an error after draining. Configure a supervisor to restart against the same data directory. Use `/readyz` for readiness and a bounded `Get` of a known document to validate the mounted database before returning traffic. `/livez` reports process liveness. See the [operations runbook](docs/operations.md#supervised-recovery).

## Administration

Enable the Admin API with mutual TLS and a dedicated archive mount. Admin readers can inspect storage status, ready secondary indexes, operations, and verified backups. Admin operators can start online backup, backup verification, and full compaction. [Admin API setup and recovery](docs/admin.md)

## Offline backup and restore

Pause dependent applications and stop Flashlight before backing up the database. Keep the backup directory immutable and restrict access to both the database and backup.

```sh
docker stop --time 30 flashlight
docker run --rm --mount type=volume,source=flashlight-data,target=/data \
  --env FLASHLIGHT_OPERATION=backup --env FLASHLIGHT_BACKUP_DIR=/data/backup "$image"
docker start flashlight

docker run --rm --mount type=volume,source=flashlight-data,target=/archive,readonly \
  --env FLASHLIGHT_OPERATION=verify-backup --env FLASHLIGHT_BACKUP_DIR=/archive/backup "$image"

docker volume create flashlight-restored
docker run --rm --mount type=volume,source=flashlight-data,target=/archive,readonly \
  --mount type=volume,source=flashlight-restored,target=/data \
  --env FLASHLIGHT_OPERATION=restore --env FLASHLIGHT_BACKUP_DIR=/archive/backup "$image"
```

This example uses the quickstart's image, container, and data volume. The backup and restore destinations must be new directories under existing parents. `verify-backup` reports the committed sequence and live storage key count. Save a verified copy outside the database host. If a command reports uncertain publication, inspect its destination before retrying. The [operations runbook](docs/operations.md#scheduled-off-host-backup) includes a reference schedule, stale-backup alert, and restore drill.

`restore` verifies the backup and reopens the new database before returning. Keep the previous database directory. To switch, start Flashlight with the restored directory and check representative `Get` and `List` requests before reopening traffic. Clients should discard cached revisions, page tokens, and unresolved batches. Reconcile application changes since the verified backup cutoff before resuming normal operation.

## Compaction

Tarp's automatic incremental compaction handles routine space reclamation on eligible sealed DATA segments. `FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES` defaults to 256 MiB. A successful `Delete` removes the document from API results immediately. Space reclamation can lag while records are in the active segment or retired files are pinned by a snapshot. [Tarp maintenance behavior](https://github.com/anaregdesign/tarp/blob/v0.17.0/docs/durability.md#maintenance-capacity-and-backup)

Monitor filesystem free space alongside `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, `tarp_tombstone_bytes`, the compaction metrics, and `Apply` latency. The unlink counter includes metadata. Use actual filesystem free space to judge capacity.

If obsolete data or tombstones persist and capacity projections show reclamation will arrive too late, consider a full compaction. Verify a recent backup and arrange enough free space for staged DATA, parity, and metadata. Use `StartCompaction` on an enabled Admin API or stop Flashlight for the offline operation below. [Admin API maintenance](docs/admin.md#inspect-the-service-and-run-maintenance)

```sh
docker stop --time 30 flashlight
docker run --rm --mount type=volume,source=flashlight-data,target=/data \
  --env FLASHLIGHT_OPERATION=compact "$image"
```

Inspect the reported cleanup result, then run `docker start flashlight`. If space is already constrained, provision staging space before running compaction.

## Prometheus metrics

Flashlight exposes `GET /metrics` on the same listener as its API. For the Docker quickstart, configure Prometheus on the Docker host to scrape `localhost:8080` over HTTPS and copy `flashlight-demo-ca.pem` into its configuration directory. Apply the API's private network restrictions to the metrics endpoint.

```yaml
scrape_configs:
  - job_name: flashlight
    scheme: https
    tls_config:
      ca_file: /etc/prometheus/flashlight-demo-ca.pem
    static_configs:
      - targets: ["localhost:8080"]
```

| Area | Metrics |
| --- | --- |
| RPC traffic and errors | `flashlight_rpc_requests_total` by method and Connect status code. A successful call has `code="ok"`. |
| RPC latency and concurrency | `flashlight_rpc_duration_seconds` and `flashlight_rpc_in_flight` by method. Latency covers handler execution after message decoding. |
| Batch and page size | `flashlight_apply_batch_operations` for decoded batches and `flashlight_list_documents_returned` for successful pages. |
| Request admission | `flashlight_rpc_admission_rejections_total` counts requests rejected before decoding by reason. |
| Query work | `flashlight_query_index_entries_examined_total` and `flashlight_query_documents_read_total`. |
| Apply path | `flashlight_storage_apply_lock_wait_seconds`, `flashlight_storage_commit_duration_seconds`, and `flashlight_storage_commit_outcomes_total`. Commit outcomes are `committed`, `not_applied`, and `unknown`. `flashlight_storage_write_capacity_errors_total` distinguishes capacity errors. `flashlight_storage_fenced` reports whether the handle requires recovery. |
| Tarp storage and cache | `tarp_live_keys`, `tarp_live_record_bytes`, `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, `tarp_tombstone_bytes`, cache usage and hit counters, `tarp_apply_commits_total`, and `tarp_applied_records_total`. |
| Automatic compaction | `tarp_compaction_pending_reclaim_bytes`, `tarp_compaction_write_reserve_bytes`, `tarp_compaction_pinned_retired_bytes`, `tarp_compaction_unlinked_bytes_total`, and `tarp_compaction_last_error`. |
| Runtime | Go runtime metrics and process metrics on supported platforms. |

Calculate p95 handler latency by method with PromQL.

```promql
histogram_quantile(0.95, sum by (le, method) (rate(flashlight_rpc_duration_seconds_bucket[5m])))
```

The application uses bounded method, status, and outcome labels. Tarp counters are cumulative since the database was opened. Selected DATA bytes measure committed segment lengths.

## Go module releases

Go versions are tagged separately as `pb/vX.Y.Z`, `sdk/vX.Y.Z`, and `server/vX.Y.Z`. Use the same release family across client and server. The [release workflow](.github/workflows/release-go.yml) checks the tagged source and builds or installs the module in a fresh Go module before creating a GitHub Release.

Flashlight provides no backward compatibility guarantees during `v0.*.*`. Public APIs, RPC contracts, and on-disk formats may change between any two v0 releases. Review the release notes before upgrading.

Server releases also publish `ghcr.io/anaregdesign/flashlight:vX.Y.Z` for Linux amd64 and arm64. Use the instructions at the matching `server/vX.Y.Z` tag when running a published image. For v0.2.0, the [service client release guide](docs/service-client-release.md) covers matching modules, mTLS, expiry indexes, and revision checks.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go client with `Get`, `List`, `Query`, `Put`, `Delete`, and `Apply` methods. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Development

Use Go 1.26.0 or later and Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

```sh
(cd pb && buf lint && buf format --diff --exit-code && buf generate)
go test -race ./pb/... ./sdk/... ./server/...
go build ./pb/... ./sdk/... ./server/...
```

[CI](.github/workflows/ci.yml) runs these checks on pull requests and pushes to `main`. It checks each Go module independently and verifies that regeneration leaves the checked-in files unchanged.

## Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and recovery contract. The [implementation plan](docs/implementation-plan.md) tracks the single-node database work in GitHub Issues.

## License

Flashlight and its `pb`, `sdk`, and `server` modules are licensed under the [MIT License](LICENSE).

## Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.
