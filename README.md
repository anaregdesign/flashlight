# Flashlight

## Overview

Flashlight is a document database for server applications. A single ConnectRPC endpoint serves multiple databases. Each database groups collections of typed Protobuf documents in a dedicated Hitch Keyspace.

[Hitch](https://github.com/anaregdesign/hitch) Stores own the data. Flashlight Servers need no local data volume. Choose [Hitch Direct or Gateway](docs/hitch.md) independently of the application SDK.

<a id="try-it-with-docker"></a>

## Quick start

From the repository root, run the disposable integration test with Go 1.26.11 or later, Docker, Bash, jq, curl and OpenSSL 1.1.1 or later.

```sh
scripts/check-hitch.sh
```

The script builds Flashlight, starts three Hitch Stores and checks both Direct and Gateway connections over mTLS. Only the Gateway can reach both networks in the second run. The tests initialize separate Keyspaces and check database isolation, reads, writes, indexed queries, change delivery across replicas, asynchronous projections, rebuilds and recovery after restart. The script removes its resources on exit.

If Docker has exhausted its address pools, [select unused private subnets](docs/hitch.md#verify-a-deployment).

## SDKs

Use Remote to call a Flashlight Server over ConnectRPC. Use Direct to run the same logic inside a trusted Go process. Both Go clients follow the [Go SDK contract](sdks/go/contract.md).

| Client | Install |
| --- | --- |
| [Go Remote](sdks/go) | `go get github.com/anaregdesign/flashlight/sdks/go@v0.14.0` |
| [Go Direct](sdks/go/direct) | `go get github.com/anaregdesign/flashlight/sdks/go/direct@v0.15.0` |
| [Node.js and Bun](sdks/node) | `npm install --save-exact flashlight-sdk@0.1.1` |

Start with [two databases on one endpoint](#shared-endpoint), [field masks in Go](#firestore-style-field-paths) or [typed reads and writes in Node.js](sdks/node/README.md).

<a id="server-configuration"></a>

## Configuration

Select the storage connection with `FLASHLIGHT_HITCH_MODE`. Initialize each fresh Keyspace with `flashlight-init` and set `FLASHLIGHT_DATABASES` on every replica. The [service setup](docs/service-client-release.md#start-the-server-with-an-expiry-index) includes a Docker deployment and an expiry index.

See the [configuration reference](docs/configuration.md) for settings and examples. The [environment contract](docs/environment.md) defines how the Server handles missing, empty and conflicting values.

## Authentication

RPCs and metrics require mutual TLS 1.3. Give each client a certificate with exactly one URI SAN. Use an absolute URI with a host and match it exactly to the grants for its role. See the [authentication contract](docs/authentication.md).

All Document identities can access every registered database. Change delivery requires a Group binding. Use separate metrics and probe identities. The [local mTLS guide](docs/mutual-tls.md#local-development) covers certificate issuance and rotation. These checks apply on loopback and to background metrics too.

## Operations

Use authenticated `/livez` to check the process and `/readyz` to check all registered manifests. Grant the scraper access to `/metrics` separately. Check [Flashlight metrics](#prometheus-metrics) and [projection lag](docs/operations.md#monitoring-background-work) before changing capacity.

Use the [Prometheus contract](docs/prometheus.md) to compare RPC latency, traffic and admission across services.

## Specification

The [service specification](docs/specification.md) covers document semantics, index consistency and recovery. The [verification record](docs/verification.md) maps these requirements to Lean proofs and executable tests.

The [Namespace proposal](docs/namespace.md) describes the planned breaking replacement for Database. The examples here use the released API.

## Migration

With Direct v0.15.0 remove outer admission and metrics middleware. The [hosting package](server/hosting) in Server v0.18.0 mounts the same API with product authentication. Hosts can now [run a projection worker](server/hosting#run-a-projection-worker) explicitly for one Keyspace. See the [hosting contract](docs/hosting.md) for limits and shutdown.

**Flashlight provides no backward compatibility during v0, including patch releases.** Public APIs, RPCs, Protobuf, SDKs, settings, database formats and backup formats can change. Review the [release versions](#go-module-releases) before upgrading.

For [Server v0.16.0](docs/configuration.md#upgrade-to-v0160), move all clients and scrapers to mTLS before switching listeners. For older deployments, [rename the single Keyspace and metrics settings](docs/configuration.md#upgrade-to-v0150). Update Go imports from `/sdk` to `/sdks/go` and run `go mod tidy`. The package name remains `sdk`.

## Product guide

### API

Every request requires a top-level `database` field. For example, Get accepts `{"database":"blog","key":{"collection":"users","id":"001"}}`. Select one database per operation, including batches and transactions. Missing names return `INVALID_ARGUMENT` and unregistered names return `NOT_FOUND`.

| RPC | Behavior |
| --- | --- |
| `Get` | Read a document by collection and ID. |
| `BatchGet` | Read multiple keys and report found and missing results in request order, including duplicates. Results need not share a snapshot. |
| `List` | Read one page of a collection in ID order. |
| `Query` | Read one page of matching documents in secondary index order. See [indexed queries](docs/query.md). |
| `Apply` | Evaluate preconditions and commit `Put` and `Delete` operations atomically. |
| `Count` | Read an eventually consistent materialized count for one complete index tuple. |
| `WatchChanges` | Stream one partition of the change feed for the Group assigned to the caller's mTLS identity. |
| `AckChanges` | Advance that Group after processing an entire delivery. |

`Get`, `BatchGet`, `List`, and `Query` accept an optional field mask. Omit it to read all fields or supply an empty mask to read only the key and timestamps.

`List` and `Query` can return short pages at shard or byte boundaries. Follow a nonempty continuation token even when the page is short. Pages are not a multi-page snapshot.

`Put` replaces the complete document body unless an `update_mask` selects the fields to change. A selected path missing from the supplied body is deleted. Set `current_document` on an operation to check existence or the current update time. `Check` requires a precondition and leaves the checked document unchanged. The Server submits at most one Hitch transaction per attempt. It rejects a batch that exceeds the [transaction budget](docs/database-design.md#storage-engine-boundary) without partially applying it. A successful batch containing one or more Puts returns their shared `update_time`.

### Node.js and Bun SDK

The [TypeScript SDK](sdks/node) provides an ES module with type declarations for Node.js 22+ and Bun. To install the [npm package](https://www.npmjs.com/package/flashlight-sdk/v/0.1.1) with Bun, run `bun add --exact flashlight-sdk@0.1.1`.

Use `new Client({ baseUrl, ca, cert, key }).database("blog")` with an HTTPS URL and PEM credentials. The [SDK guide](sdks/node/README.md) covers typed reads, JSON and object writes, atomic batches, indexed queries, counts and explicit change acknowledgments.

### Go SDK

Import `github.com/anaregdesign/flashlight/sdks/go` for document fields, [typed writes](docs/service-client-release.md#write-typed-values), [range queries](docs/service-client-release.md#query-and-apply-update-time-checks), transactions and change streams. The SDK exposes the generated types through Go type aliases, so applications can omit the Protobuf package import. See [release versions](#go-module-releases) and [mTLS client setup](docs/mutual-tls.md#go-sdk).

#### Shared endpoint

Initialize each fresh Keyspace separately with [Direct or Gateway connection settings](docs/service-client-release.md#start-the-server-with-an-expiry-index) in the environment. Set the [inbound certificate paths and Document URI grants](docs/configuration.md#listener-and-tls) for the Server.

```sh
FLASHLIGHT_HITCH_KEYSPACE=blog flashlight-init
FLASHLIGHT_HITCH_KEYSPACE=sns flashlight-init
FLASHLIGHT_DATABASES='["blog","sns"]' flashlight
```

All authorized Document clients can access every registered database. [Database routing and operational boundaries](docs/database-design.md#database-routing)

```go
package example

import (
	"context"
	"net/http"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func readUsers(ctx context.Context, httpClient *http.Client, baseURL string) (sdk.Document, sdk.Document, error) {
	connection := sdk.NewClient(httpClient, baseURL)
	blog := connection.Database("blog")
	sns := connection.Database("sns")
	key := sdk.Key{Collection: "users", ID: "001"}
	// The same key addresses independent documents in each database.
	first, err := blog.Get(ctx, key)
	if err != nil {
		return sdk.Document{}, sdk.Document{}, err
	}
	second, err := sns.Get(ctx, key)
	return first, second, err
}
```

#### Firestore-style field paths

Use `sdk.DocumentMask{"id", "name"}` with `client.Get` to select the top-level `id` and `name` fields. Use `profile.country` for a nested field and `` metadata.`display.name` `` for a key named `display.name` inside `metadata`. Read the document ID from `doc.Key.ID` and the stored `id` field from `doc.Fields["id"]`. [Field path syntax](docs/database-design.md#field-masks)

Create the document with `client.Put`, then use its update time to guard a `client.Patch`. The patch mask selects only the fields being changed. The read mask also includes fields the patch leaves intact.

```go
package example

import (
	"context"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func createAndRenameAccount(ctx context.Context, client *sdk.Database) (sdk.Document, error) {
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

### Changes and asynchronous indexes

`WatchChanges` opens a server stream. Use Go's `client.Watch` to handle notices sequentially and acknowledge each complete delivery, or `client.WatchChanges` and `client.AckChanges` for manual control. The Go SDK reconnects from the Group's durable position after transient disconnects. In [Node.js and Bun](sdks/node/README.md#consume-changes), explicitly acknowledge deliveries and reopen interrupted streams. Deduplicate by event ID. [Go examples and gap recovery](docs/changes.md#consume-changes)

Enroll collections at initialization. The fixture uses a protected Hitch Topic that retains each event until every Group acknowledges it. A stalled consumer can eventually block new publications. Indexes remain synchronous by default. Use `flashlight-project` for asynchronous indexes. Their Query calls require `AllowEventual: true`. Count and asynchronous Query can both lag primary writes.

### Parallel writes and upgrades

Independent document keys can commit concurrently. All Puts within one Apply share a microsecond timestamp. Compare `UpdateTime` only for the same document key, including across deletion and recreation. Deletion retains a nine-byte marker at that key. Follow List tokens even on empty pages. See [write semantics and costs](docs/database-design.md#independent-writes-and-document-history).

Flashlight Servers are stateless. Route successive requests to any replica that serves the same set of databases. Each write reads the current records from Hitch and validates all guards in one transaction. [Running multiple replicas](docs/operations.md#running-multiple-replicas)

The [release versions](#go-module-releases) use `flashlight.v1`, Flashlight manifest version 3, Hitch Store format 12 and logical backup format 6. Every Hitch-backed command requires an explicit mode and certificates for the selected route. Update the Keyspace grants on all voters. For incompatible formats follow the [controlled transfer](docs/operations.md#restore-drill-and-cutover) into a fresh cluster. Keep the source intact and reject incompatible backups or volumes.

Projection workers [process independent keys concurrently](docs/projection-pipeline.md) and aggregate changes to shared counts. Use [managed assignments and filtered subscriptions](docs/managed.md) for Kubernetes, or run a worker per fixed partition. Keep the projection Group protected. [Monitor lag and capacity](docs/operations.md#monitoring-background-work), [limit background work](docs/governor.md) and review the [failure and ACK rules](docs/projection-operations.md). See the [projection benchmark](benchmarks/projection.md) for its measurement boundary.

### Recover from an uncertain commit

A lost response, deadline, or `*sdk.CommitOutcomeUnknown` detail on `UNAVAILABLE` can leave an Apply outcome uncertain. Do not retry blindly. Reconcile against current state, using application-level operation IDs when necessary to distinguish a prior commit from a later writer.

### Administration

Set `FLASHLIGHT_DATABASES` on each Server to the same nonempty JSON array of distinct database names. Set `FLASHLIGHT_HITCH_KEYSPACE` to one name for each initializer, manager, projection or rebuild process. All registered manifests must be valid for startup and readiness. Never rerun initialization on a populated Keyspace.

Initialize a dedicated, empty Keyspace with `flashlight-init` and declare the indexes and optional feed together. Pause writes and projection workers before a [one-shot or resumable rebuild](docs/rebuild.md) of asynchronous indexes. Flashlight has no Admin RPCs, live catalog changes, local backup format or online compaction commands. Use Hitch's [online backup and restore](docs/operations.md#online-backup) procedure. Preserve the source when [transferring data](docs/admin.md#replace-an-older-format).

`/readyz` requires successful manifest checks for all registered databases and a Server accepting traffic. It does not verify all shards or projection progress. `/livez` reports process liveness. A running Server can recover readiness after a transient Hitch outage. [Administration](docs/admin.md) · [Operations](docs/operations.md)

### Prometheus metrics

Flashlight exposes `GET /metrics` on the same private listener as the API. See the [shared Prometheus contract](docs/prometheus.md) and [migration queries](docs/operations.md#rpc-metrics-migration). [Configure Prometheus](docs/mutual-tls.md#prometheus) with a certificate for the metrics role.

| Area | Metrics |
| --- | --- |
| RPC traffic and errors | `flashlight_rpc_requests_total` by method and Connect status code. A successful call has `code="ok"`. |
| RPC latency and concurrency | `flashlight_rpc_duration_seconds` and `flashlight_rpc_in_flight` by method. Latency covers Connect handler execution, starting after message decoding for unary calls. |
| HTTP processing and concurrency | `flashlight_http_document_duration_seconds` and `flashlight_http_document_in_flight` by method. These metrics cover admitted requests through the Connect handler, including decoding and response encoding. |
| Batch and page size | `flashlight_apply_batch_operations` for decoded batches, and `flashlight_list_documents_returned` and `flashlight_query_documents_returned` for successful pages. |
| Request admission | `flashlight_rpc_admission_rejections_total` counts early rejections by pool and reason. `flashlight_rpc_admission_in_flight` and `flashlight_rpc_admission_capacity` give occupied and configured slots for each pool. |
| BatchGet key slots | `flashlight_batch_get_keys_total` counts requested, duplicate, found, and missing slots on successful calls. |
| Query work | `flashlight_query_index_entries_examined_total` counts returned covering rows, `flashlight_query_documents_read_total` counts decode attempts, and `flashlight_query_document_bytes_read_total` counts encoded bytes before projection. |
| Hitch Apply | `flashlight_storage_commit_duration_seconds` times SDK Apply attempts, and `flashlight_storage_commit_outcomes_total` counts `committed`, `not_applied`, and `unknown` outcomes. Attempts include check-only transactions and can outnumber successful RPCs. |
| Hitch readiness | `flashlight_hitch_keyspace_ready` reports whether all databases passed their latest authenticated manifest checks, not the HTTP drain flag or health of other shards. |
| Runtime | Go runtime metrics and process metrics on supported platforms. |

For `WatchChanges`, each RPC and HTTP observation covers the stream lifetime. A reconnect starts a new observation. Use `flashlight_rpc_in_flight{method="WatchChanges"}` to track active handlers. Measure delivery delay separately.

Calculate p95 unary handler latency by method with PromQL.

```promql
histogram_quantile(0.95, sum by (le, method) (rate(flashlight_rpc_duration_seconds_bucket{method!="WatchChanges"}[5m])))
```

Use Hitch Store telemetry separately for replication, engine work, and capacity. The Flashlight Apply histogram measures the SDK boundary, not the time of an individual Store phase.

### Go module releases

| Component | Version | Used by |
| --- | --- | --- |
| Flashlight Go SDK | [`sdks/go/v0.14.0`](https://github.com/anaregdesign/flashlight/releases/tag/sdks/go/v0.14.0) | Go applications |
| Flashlight Direct Go SDK | [`sdks/go/direct/v0.15.0`](https://github.com/anaregdesign/flashlight/releases/tag/sdks/go/direct/v0.15.0) | Trusted Go hosts and Flashlight Server |
| Flashlight Server | [`server/v0.18.0`](https://github.com/anaregdesign/flashlight/releases/tag/server/v0.18.0) | `ghcr.io/anaregdesign/flashlight:v0.18.0` |
| Flashlight Protobuf | [`pb/v0.10.0`](https://github.com/anaregdesign/flashlight/releases/tag/pb/v0.10.0) | Flashlight SDK and Server |
| Hitch Go SDK | [`sdk/v0.15.1`](https://github.com/anaregdesign/hitch/releases/tag/sdk/v0.15.1) | Direct Go SDK and Flashlight Server |
| Hitch Protobuf | [`pb/v0.14.0`](https://github.com/anaregdesign/hitch/releases/tag/pb/v0.14.0) beta | Hitch SDK |
| Hitch Store and Gateway | [`v0.19.0`](https://github.com/anaregdesign/hitch/releases/tag/v0.19.0) | Flashlight storage cluster and optional Gateway endpoint |

Go modules have independent tags. Keep the current `pb` tag when the schema and bindings are unchanged. After a Protobuf change, publish `pb` first and pin that released version in the dependent modules. Publish the common SDK, Direct module and Server in that order. Use `scripts/check-modules.sh --tidy` to refresh prepublication checksums after source changes. The source workspace uses the local `pb` module. The [release workflow](.github/workflows/release-go.yml) builds or installs the tagged module in a fresh Go module before creating a GitHub Release. The Server check installs all [six commands](docs/admin.md) at the tagged version.

Server releases also publish `ghcr.io/anaregdesign/flashlight:vX.Y.Z` for Linux amd64 and arm64. Use the instructions at the matching `server/vX.Y.Z` tag. The [service client guide](docs/service-client-release.md) covers matching modules, mTLS, expiry indexes, and update-time checks.

### Go modules

| Directory | Responsibility |
| --- | --- |
| [`pb/`](pb) | Protobuf definitions, Buf configuration, and generated Go messages and ConnectRPC bindings. |
| [`sdks/go/`](sdks/go) | Go client for typed reads and queries, JSON writes and patches, atomic batches, optimistic transactions, change consumption and materialized counts. |
| [`sdks/go/direct/`](sdks/go/direct) | Embedded document logic, ConnectRPC Handler, projections and Hitch adapter. |
| [`server/`](server) | Standalone commands, listener, identity, transport admission and operational configuration. |

The [Go SDK contract](sdks/go/contract.md) covers both routes. Remote applications import the common module without a Hitch dependency. The root workspace includes all four modules for local development.

### Development

Use Go 1.26.11 on the Go 1.26 release line, or Go 1.27.4 or later. Use Buf 1.72 or later for Protobuf changes and commit the generated files under `pb/` and `sdks/node/src/gen/` with their schema changes. [Go release history](https://go.dev/doc/devel/release) · [TypeScript development and package tests](sdks/node/README.md#develop-from-a-checkout)

```sh
(cd pb && buf lint && buf format --diff --exit-code && buf generate)
go test -race ./pb/... ./sdks/go/... ./sdks/go/direct/... ./server/...
go build ./pb/... ./sdks/go/... ./sdks/go/direct/... ./server/...
(cd formal && lake build)
```

[CI](.github/workflows/ci.yml) verifies the Go modules and generated bindings, runs the live Hitch integration, and builds the [Lean model](docs/database-design.md#5-formal-model-and-verification) with the pinned [`lean-toolchain`](formal/lean-toolchain). Install that toolchain (for example via Elan) before running `lake build`. See the [storage contracts](docs/storage-contracts.md) for the Glossary, proof audit and differential tests.

Run the [end-to-end benchmarks](benchmarks/README.md) with `HITCH_FIXTURE_MODE=direct` or `HITCH_FIXTURE_MODE=gateway` against a disposable Flashlight instance and three pinned Hitch Stores. Preserve the raw measurements and provenance when making performance claims.

### Design and roadmap

The [database specification](docs/database-design.md) defines the API, persistence, and recovery contracts. The [verification guide](docs/implementation-plan.md) maps those contracts to the model, CI, and operational exercises.

### License

Flashlight and its `pb`, `sdks/go`, `sdks/go/direct` and `server` modules are licensed under the [MIT License](LICENSE).

### Repository language

Use English for issue titles, descriptions, comments, and all repository documentation.
