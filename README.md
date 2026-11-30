# Flashlight

Flashlight is a single-node document database for server applications. It serves typed Protobuf documents over ConnectRPC and stores the same Document message in Tarp.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Public APIs, RPC and Protobuf contracts, SDKs, configuration, database formats, and backup formats can change in every release. Review the release notes before upgrading.

## Quick start with Docker

Build the image from an up-to-date checkout of `main`, initialize a named data volume once, and create a local TLS certificate for `localhost`. The TLS helper exports the public certificate for `curl` and keeps the private key inside its Docker volume.

```sh
docker build --tag flashlight:local .
image=flashlight:local
docker volume create flashlight-data
docker volume create flashlight-demo-tls
docker run --rm --entrypoint /usr/local/bin/flashlight-init \
  --mount type=volume,source=flashlight-data,target=/data "$image"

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

The image starts the Server by default and sets `FLASHLIGHT_DATA_DIR=/data/db`. Reuse the data volume when replacing a container with the same release. Place Docker options such as `--env` and `--env-file` before the image name and end each invocation at the image name. See the [configuration reference](docs/configuration.md) and the [mutual TLS setup](docs/mutual-tls.md).

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `BatchGet` | Read multiple keys from one snapshot and report found and missing results in request order. |
| `List` | Read one page of a collection in ID order. |
| `Query` | Read one page of matching documents in secondary index order. See [indexed queries](docs/query.md). |
| `Apply` | Evaluate preconditions and commit `Put` and `Delete` operations atomically. |

`Get`, `BatchGet`, `List`, and `Query` accept an optional field mask. Omit it to read all fields or supply an empty mask to read only the key and timestamps.

`Put` replaces the complete document body unless an `update_mask` selects the fields to change. A selected path missing from the supplied body is deleted. Set `current_document` on an operation to check existence or the current update time. `Check` requires a precondition and leaves the checked document unchanged. A failed precondition leaves the entire batch unapplied. A successful batch containing one or more Puts returns their shared `update_time`.

## Go SDK

This example uses the Server and Go SDK from the same checkout. If you use a tagged release, follow the README at its tag. [Go workspace setup](docs/service-client-release.md) · [Releases](https://github.com/anaregdesign/flashlight/releases)

### Firestore-style field paths

Use `sdk.DocumentMask{"id", "name"}` with `client.Get` to select the top-level `id` and `name` fields. Use `profile.country` for a nested field and `` metadata.`display.name` `` for a key named `display.name` inside `metadata`. Read the document ID from `doc.Key.ID` and the stored `id` field from `doc.Fields["id"]`. [Field path syntax](docs/database-design.md#field-masks)

Create the document with `client.Put`, then use its update time to guard a `client.Patch`. The patch mask selects only the fields being changed. The read mask also includes fields the patch leaves intact.

```go
package example

import (
	"context"

	"github.com/anaregdesign/flashlight/sdk"
)

func createAndRenameAccount(ctx context.Context, client *sdk.Client) (sdk.Document, error) {
	key := sdk.Key{Collection: "accounts", ID: "example"}
	initial := `{
		"id": "acct-123",
		"name": "Aki",
		"profile": {"country": "JP"},
		"metadata": {"display.name": "Aki"}
	}`
	updated, err := client.Put(ctx, key, initial, sdk.Exists(false))
	if err != nil {
		return sdk.Document{}, err
	}
	patchMask := sdk.DocumentMask{"name", "metadata.`display.name`"}
	rename := `{"name":"Aki Tanaka","metadata":{"display.name":"Aki T."}}`
	_, err = client.Patch(ctx, key, rename, patchMask, sdk.UpdatedAt(updated))
	if err != nil {
		return sdk.Document{}, err
	}
	readMask := sdk.DocumentMask{"id", "name", "profile.country", "metadata.`display.name`"}
	return client.Get(ctx, key, readMask)
}
```

The SDK converts JSON to typed values and uses binary Protobuf by default. Reads return typed values in `Document.Fields` and UTC `time.Time` values in `Document.CreateTime` and `Document.UpdateTime`. [JSON writes, batches, and transactions](docs/service-client-release.md#write-and-patch-with-json)

## Recover from an uncertain commit

A lost response, a deadline, or the `CommitOutcomeUnknown` detail on `UNAVAILABLE` can leave the result of `Apply` uncertain. Use `Get` to inspect the current documents before deciding how to proceed. If an update time changed, compute any new operation from the current state.

When storage requires recovery, the Server fences the handle, stops accepting new requests, and exits with an error after draining. Configure a supervisor to restart against the same data directory. Use `/readyz` for readiness and a bounded `Get` of a known document to validate the mounted database before returning traffic. `/livez` reports process liveness. See the [operations runbook](docs/operations.md#supervised-recovery).

## Administration

Enable the Admin API with mutual TLS and a dedicated archive mount. Admin readers can inspect storage status, ready secondary indexes, operations, and verified backups. Admin operators can create, rebuild, or drop secondary indexes and start backup, backup verification, and full compaction while the Server is running. [Admin API setup and recovery](docs/admin.md)

## Verify and restore a backup offline

Create a backup with `StartBackup`, wait for successful verification, and record its backup ID. The following commands verify a generation on the archive and recover it into a new volume. Set `image` to the release used to create the backup and `generation` to the directory for the recorded backup ID. Keep the archive mounted read-only during recovery.

```sh
generation=/srv/flashlight-admin/backups/RECORDED_BACKUP_ID
docker run --rm --entrypoint /usr/local/bin/flashlight-verify-backup \
  --mount "type=bind,source=$generation,target=/archive,readonly" \
  --env FLASHLIGHT_BACKUP_DIR=/archive "$image"

docker volume create flashlight-restored
docker run --rm --entrypoint /usr/local/bin/flashlight-restore \
  --mount "type=bind,source=$generation,target=/archive,readonly" \
  --mount type=volume,source=flashlight-restored,target=/data \
  --env FLASHLIGHT_BACKUP_DIR=/archive "$image"
```

The restore destination must be a new directory under an existing parent. `flashlight-verify-backup` reports the committed sequence and live storage key count. Save a verified copy outside the database host. If a command reports uncertain publication, inspect its destination before retrying. [Backup scheduling and restore drills](docs/operations.md#scheduled-off-host-backup)

`flashlight-restore` verifies the backup and reopens the new database before returning. Keep the previous database directory. To switch, start Flashlight with the restored directory and check representative `Get` and `Query` requests before reopening traffic. Clients should discard cached update times, page tokens, and unresolved batches. Reconcile application changes since the verified backup cutoff before resuming normal operation.

## Compaction

Tarp's automatic incremental compaction handles routine space reclamation on eligible sealed DATA segments. `FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES` defaults to 256 MiB. A successful `Delete` removes the document from API results immediately. Space reclamation can lag while records are in the active segment or retired files are pinned by a snapshot. [Tarp maintenance behavior](https://github.com/anaregdesign/tarp/blob/v0.17.0/docs/durability.md#maintenance-capacity-and-backup)

Monitor filesystem free space alongside `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, `tarp_tombstone_bytes`, the compaction metrics, and `Apply` latency. The unlink counter includes metadata. Use actual filesystem free space to judge capacity.

If obsolete data or tombstones persist and capacity projections show reclamation will arrive too late, verify a recent backup and arrange enough free space for staged DATA, parity, and metadata. Start a full compaction with `StartCompaction`, then inspect the result with `GetOperation`. [Admin API maintenance](docs/admin.md#inspect-the-service-and-run-maintenance)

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
| HTTP processing and concurrency | `flashlight_http_document_duration_seconds` and `flashlight_http_document_in_flight` by method. These metrics cover admitted requests through the Connect handler, including decoding and response encoding. |
| Batch and page size | `flashlight_apply_batch_operations` for decoded batches, and `flashlight_list_documents_returned` and `flashlight_query_documents_returned` for successful pages. |
| Request admission | `flashlight_rpc_admission_rejections_total` counts requests rejected before decoding by reason. |
| BatchGet key slots | `flashlight_batch_get_keys_total` counts requested, duplicate, found, and missing slots on successful calls. Compare requested minus duplicate slots with storage lookup attempts in error-free intervals. |
| Query work | `flashlight_query_index_entries_examined_total`, `flashlight_query_documents_read_total`, and the encoded bytes delivered to the document codec in `flashlight_query_document_bytes_read_total`. |
| Storage phases and read work | `flashlight_storage_phase_duration_seconds` by operation and phase. Query separates value delivery, decode, and semantic validation. `flashlight_storage_read_work_total` counts BatchGet lookup attempts, List decoded candidates, and index backfill rows. |
| Apply path | `flashlight_storage_apply_lock_wait_seconds`, `flashlight_storage_commit_duration_seconds`, and `flashlight_storage_commit_outcomes_total`. Commit outcomes are `committed`, `not_applied`, and `unknown`. `flashlight_storage_write_capacity_errors_total` distinguishes capacity errors. `flashlight_storage_fenced` reports whether the handle requires recovery. |
| Apply record amplification | `flashlight_storage_apply_records_total` counts records submitted to Tarp by kind. Compare it with the Apply batch size and commit outcomes. |
| Apply coalescing | `flashlight_storage_commit_requests` counts the number of logical Apply requests in each Tarp commit attempt. `flashlight_storage_apply_group_stops_total` records why selection stopped before preparation. Queued Apply requests can share a commit when all their document dependencies are disjoint. Checks count as dependencies and each mutating request receives its own update time. |
| Tarp storage and cache | `tarp_live_keys`, `tarp_live_record_bytes`, `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, `tarp_tombstone_bytes`, cache usage and hit counters, `tarp_apply_commits_total`, and `tarp_applied_records_total`. |
| Tarp commit phases | `tarp_commit_phase_duration_seconds` observes individual foreground write phases by phase, path, and outcome. The rotation phase includes the durable work for rotating commits. |
| Automatic compaction | `tarp_compaction_pending_reclaim_bytes`, `tarp_compaction_write_reserve_bytes`, `tarp_compaction_pinned_retired_bytes`, `tarp_compaction_unlinked_bytes_total`, and `tarp_compaction_last_error`. |
| Runtime | Go runtime metrics and process metrics on supported platforms. |

Calculate p95 handler latency by method with PromQL.

```promql
histogram_quantile(0.95, sum by (le, method) (rate(flashlight_rpc_duration_seconds_bucket[5m])))
```

Use histogram sums when comparing time spent in storage phases. The expression below returns seconds of phase work per wall-clock second. Concurrent requests can yield values above one.

```promql
sum by (operation, phase) (rate(flashlight_storage_phase_duration_seconds_sum[5m]))
```

The Query `document_read` phase includes `value_fetch`, `document_decode`, and `document_validate`. `value_fetch` also includes typed key preparation and codec dispatch. Compare the three component sums when examining read cost. The Apply `pack_commit` phase measures batch assembly, which can repeat when a request is canceled before submission.

Metrics use bounded labels. Tarp counters are cumulative since the database was opened. Selected DATA bytes measure committed segment lengths.

## Go module releases

Go versions are tagged separately as `pb/vX.Y.Z`, `sdk/vX.Y.Z`, and `server/vX.Y.Z`. Use the same release family across client and server. After a Protobuf change, publish `pb` first and pin that released version in `sdk/go.mod` and `server/go.mod` before tagging either module. The source workspace uses the local `pb` module. The [release workflow](.github/workflows/release-go.yml) builds or installs the tagged module in a fresh Go module before creating a GitHub Release.

Server releases also publish `ghcr.io/anaregdesign/flashlight:vX.Y.Z` for Linux amd64 and arm64. Use the instructions at the matching `server/vX.Y.Z` tag. The [service client guide](docs/service-client-release.md) covers matching modules, mTLS, expiry indexes, and update-time checks.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go client for typed reads and queries, JSON writes and patches, atomic batches, and optimistic transactions. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Development

Use Go 1.26.11 on the Go 1.26 release line, or Go 1.27.4 or later. Use Buf 1.72 or later for Protobuf changes and commit the generated files under `pb/` with their schema changes. [Go release history](https://go.dev/doc/devel/release)

```sh
(cd pb && buf lint && buf format --diff --exit-code && buf generate)
go test -race ./pb/... ./sdk/... ./server/...
go build ./pb/... ./sdk/... ./server/...
```

[CI](.github/workflows/ci.yml) verifies generated files and builds and tests all three modules on pull requests and pushes to `main`. The Server suite runs with the race detector and exercises Document and Admin RPCs over binary Protobuf and Connect JSON, including authorization on the mTLS listener.

Run the [end-to-end benchmarks](benchmarks/README.md) against a disposable Flashlight instance with Prometheus. The runner records Go SDK latency and throughput alongside Server and Tarp metrics for the measured window.

## Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and recovery contract. The [implementation plan](docs/implementation-plan.md) tracks the single-node database work in GitHub Issues.

## License

Flashlight and its `pb`, `sdk`, and `server` modules are licensed under the [MIT License](LICENSE).

## Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.
