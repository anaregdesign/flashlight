# Flashlight

Flashlight is a single-node document database for server applications. It stores JSON documents in Tarp and exposes a Protobuf API over ConnectRPC. Flint is the first client.

## Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdk/`](sdk) | Go client with `Get`, `List`, and `Write` methods. |
| [`server/`](server) | The Flashlight service, including the ConnectRPC handler, document logic, and Tarp storage adapter. |

`pb` is the shared API contract. Both client and server code can use it without depending on each other. The root workspace includes all three modules for local development.

## Quick start

Use Go 1.26.0 or later. Install Flashlight and start the service with a dedicated data directory whose parent exists.

```sh
go install github.com/anaregdesign/flashlight/server/cmd/flashlight@v0.0.0
flashlight -data ./flashlight-data
```

Flashlight listens on `127.0.0.1:8080` by default. Set `-listen` to change the address. A listener outside numeric loopback requires `-tls-cert` and `-tls-key`. Restrict access to authorized application hosts on a private network. The service relies on the deployment to control access.

## API

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `List` | Read one page of a collection in ID order. |
| `Write` | Apply conditional creates, replacements, and deletes in one durable batch. Replacements and deletes require the current revision. |

Go clients can import `github.com/anaregdesign/flashlight/sdk` or use the ConnectRPC bindings in `pb` directly. In Connect JSON requests, `jsonBody` contains base64-encoded JSON bytes. This example stores `{"active":true}` and reads it back.

```sh
curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Write \
  -H 'Content-Type: application/json' \
  --data '{"operations":[{"key":{"collection":"accounts","id":"example"},"create":{"jsonBody":"eyJhY3RpdmUiOnRydWV9"}}]}'

curl --fail-with-body -sS http://127.0.0.1:8080/flashlight.v1.DocumentService/Get \
  -H 'Content-Type: application/json' \
  --data '{"key":{"collection":"accounts","id":"example"}}'
```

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
| Batch and page size | `flashlight_write_batch_operations` for decoded writes and `flashlight_list_documents_returned` for successful pages. |
| Write path | `flashlight_storage_write_lock_wait_seconds`, `flashlight_storage_commit_duration_seconds`, and `flashlight_storage_commit_outcomes_total`. Commit outcomes are `committed`, `not_applied`, and `unknown`. |
| Tarp storage and cache | `tarp_live_keys`, `tarp_live_record_bytes`, `tarp_selected_data_bytes`, `tarp_obsolete_put_bytes`, cache usage and hit counters, and published commits and records. |
| Automatic compaction | `tarp_compaction_pending_reclaim_bytes`, `tarp_compaction_pinned_retired_bytes`, `tarp_compaction_unlinked_bytes_total`, and `tarp_compaction_last_error`. |
| Runtime | Go runtime metrics and process metrics on supported platforms. |

Calculate p95 handler latency by method with PromQL.

```promql
histogram_quantile(0.95, sum by (le, method) (rate(flashlight_rpc_duration_seconds_bucket[5m])))
```

The application uses bounded method, status, and outcome labels. Tarp counters are cumulative since the database was opened. Selected DATA bytes measure committed segment lengths.

## Go module releases

Each Go module has its own version tags and installation command.

| Module | Initial tag | Installation |
| --- | --- | --- |
| `pb` | `pb/v0.0.0` | `go get github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect@v0.0.0` |
| `sdk` | `sdk/v0.0.0` | `go get github.com/anaregdesign/flashlight/sdk@v0.0.0` |
| `server` | `server/v0.0.0` | `go install github.com/anaregdesign/flashlight/server/cmd/flashlight@v0.0.0` |

For a new API version, release `pb` first and pin that version in the SDK and server before tagging them. The [release workflow](.github/workflows/release-go.yml) checks the tagged source and builds or installs the published module in a fresh Go module before creating a GitHub Release. Go resolves the version from the Git tag, so verify the source before pushing it.

## Development

Run the server from a checkout with `go -C server run ./cmd/flashlight -data ../flashlight-data`. Use Buf 1.72 or later for Protobuf changes. Commit the generated Go files under `pb/` with their schema changes.

```sh
(cd pb && buf lint && buf format --diff --exit-code && buf generate)
go test -race ./pb/... ./sdk/... ./server/...
go build ./pb/... ./sdk/... ./server/...
```

[CI](.github/workflows/ci.yml) runs these checks on pull requests and pushes to `main`. It checks each Go module independently and verifies that regeneration leaves the checked-in files unchanged.

## Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and Flint integration. The [implementation plan](docs/implementation-plan.md) covers offline recovery tools, Flint integration, and the milestones leading to leaderless high availability.

## License

Flashlight and its `pb`, `sdk`, and `server` modules are licensed under the [MIT License](LICENSE).

## Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.
