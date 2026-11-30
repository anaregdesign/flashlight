# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go client with `Get`, `List`, `Query`, `Put`, `Delete`, and `Apply` methods. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Quick start

Use Go 1.26.0 or later. Initialize a new database in a dedicated directory whose parent exists, then start Flashlight on that database.

```sh
go run ./server/cmd/flashlight init -data ./flashlight-data
go run ./server/cmd/flashlight -data ./flashlight-data
```

Normal startup requires an existing database. Flashlight listens on `127.0.0.1:8080` by default. Set `-listen` to change the address. A listener outside numeric loopback requires `-tls-cert` and `-tls-key`. Restrict access to authorized application hosts on a private network. Use [mutual TLS](docs/mutual-tls.md) to authenticate application and monitoring identities.

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `List` | Read one page of a collection in ID order. |
| `Query` | Read one page of matching documents in secondary index order. See [indexed queries](docs/query.md). |
| `Apply` | Commit conditional `Put` and `Delete` operations as one durable batch. |

`Put` requires either `if_absent` to insert a document or `expected_revision` to replace it. `Delete` requires `expected_revision`. `Apply` returns fresh revisions for its `Put` operations in input order. The Go SDK also exposes single-operation `Put` and `Delete` methods that use `Apply`.

Go clients can import `github.com/anaregdesign/flashlight/sdk` or use the ConnectRPC bindings in `pb` directly. In Connect JSON requests, `jsonBody` contains base64-encoded JSON bytes. This example stores `{"active":true}` and reads it back.

```sh
curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Apply \
  -H 'Content-Type: application/json' \
  --data '{"operations":[{"key":{"collection":"accounts","id":"example"},"put":{"jsonBody":"eyJhY3RpdmUiOnRydWV9","ifAbsent":{}}}]}'

curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Get \
  -H 'Content-Type: application/json' \
  --data '{"key":{"collection":"accounts","id":"example"}}'
```

## Recover from an uncertain commit

A lost response, a deadline, or the `CommitOutcomeUnknown` detail on `UNAVAILABLE` can leave the result of `Apply` uncertain. Use `Get` to inspect the current documents before deciding how to proceed. If a revision changed, compute any new operation from the current state.

When storage requires recovery, the Server fences the handle, stops accepting new requests, and exits with an error after draining. Configure a supervisor to restart against the same data directory. Use `/readyz` for readiness and a bounded `Get` of a known document to validate the mounted database before returning traffic. `/livez` reports process liveness. See the [operations runbook](docs/operations.md#supervised-recovery).

## Offline backup and restore

Pause dependent applications and stop Flashlight before backing up the database. Keep the backup directory immutable and restrict access to both the database and backup.

```sh
flashlight backup -data ./flashlight-data -backup ./flashlight-backup
flashlight verify-backup -backup ./flashlight-backup
flashlight restore -backup ./flashlight-backup -data ./flashlight-restored
```

The backup and restore destinations must be new directories under existing parents. `verify-backup` reports the committed sequence and live storage key count. Save a verified copy outside the database host. If a command reports uncertain publication, inspect its destination before retrying. The [operations runbook](docs/operations.md#scheduled-off-host-backup) includes a reference schedule, stale-backup alert, and restore drill.

`restore` verifies the backup and reopens the new database before returning. Keep the previous database directory. To switch, start Flashlight with the restored directory and check representative `Get` and `List` requests before reopening traffic. Clients should discard cached revisions, page tokens, and unresolved batches. Reconcile application changes since the verified backup cutoff before resuming normal operation.

## Compaction

Tarp automatically reclaims eligible sealed DATA segments in the background. The default segment target is 256 MiB. A successful `Delete` removes the document from API results immediately. Space reclamation can lag while records are in the active segment or retired files are pinned by a snapshot.

Monitor filesystem free space alongside `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, `tarp_tombstone_bytes`, the compaction metrics, and `Apply` latency. The unlink counter includes metadata. Use actual filesystem free space to judge capacity.

If obsolete data or tombstones persist and capacity projections show reclamation will arrive too late, schedule an offline full compaction. Verify a recent backup, arrange enough free space for staged DATA, parity, and metadata, and stop Flashlight before running it.

```sh
flashlight compact -data ./flashlight-data
```

Inspect the reported cleanup result before restarting. If space is already constrained, provision staging space before running compaction.

## Prometheus metrics

The server built from `main` exposes `GET /metrics` on the same listener as its API. The default target is `127.0.0.1:8080`. For a TLS listener, use `scheme: https` and configure Prometheus to trust the server certificate. Apply the API's private network restrictions to the metrics endpoint.

```yaml
scrape_configs:
  - job_name: flashlight
    static_configs:
      - targets: ["127.0.0.1:8080"]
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

The `v0.0.0` tags use the original `Write` RPC. To migrate, send `Apply` with `Put{if_absent}` for an insertion and `Put{expected_revision}` for a replacement. Send `Delete` with the current revision in the same `Apply` shape. Update clients and servers together. Update dashboards to use the `Apply` RPC label and the batch, lock, and Tarp metric names above. The on-disk encoding is unchanged.

## Server container

The `server/vX.Y.Z` release workflow publishes `ghcr.io/anaregdesign/flashlight:vX.Y.Z` for Linux amd64 and arm64. Use a version tag to keep the server and SDK in the same release family.

The example builds the current checkout. For a deployed release, set `image` to the corresponding published tag.

```sh
docker build -t flashlight:local .
image=flashlight:local
docker volume create flashlight-data
docker run --rm --mount type=volume,source=flashlight-data,target=/data \
  "$image" init -data /data/db
docker run -d --restart on-failure:5 --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  "$image" \
  -data /data/db -listen 0.0.0.0:8080 \
  -tls-cert /tls/cert.pem -tls-key /tls/key.pem
```

The example expects `tls/cert.pem` and `tls/key.pem` with a certificate valid for `localhost`. Configure clients to trust its issuer. The image runs as UID and GID `65532`. Give that identity read access to the TLS files and write access to `/data` when using a host bind mount. Keep the private key restricted to authorized users. A Docker named volume preserves the database across container replacement.

Stop the server and reuse its data volume for offline maintenance. This example creates a backup in a new directory on the volume. Verify it and keep a copy outside the database host as described in [Offline backup and restore](#offline-backup-and-restore).

```sh
docker stop --time 30 flashlight
docker run --rm --mount type=volume,source=flashlight-data,target=/data \
  "$image" \
  backup -data /data/db -backup /data/backup
docker start flashlight
```

## Development

Use Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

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
