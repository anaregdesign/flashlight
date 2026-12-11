# Flashlight Database Design

Flashlight serves typed documents over ConnectRPC. Each Server uses the public Hitch Go SDK to access one dedicated Keyspace on a Hitch Store cluster. The Server does not open or own a local database.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** The application contract, Protobuf schema, storage encoding, and recovery artifacts can change in every release.

## 1. Document model

One Flashlight Keyspace is one logical database. The pair `(collection, id)` identifies a document. Both components are case-sensitive ASCII strings made up of letters, digits, periods, underscores, tildes, and hyphens. Clients assign IDs. A successful `Put` implicitly establishes the collection if needed.

`Document` carries its key, `create_time`, `update_time`, and a map of field names to typed `Value` messages. Each value selects one Protobuf `oneof` member. The server assigns both timestamps in UTC with microsecond precision.

| Value | Representation |
| --- | --- |
| Null, boolean, and string | Explicit null enum, Protobuf `bool`, and UTF-8 `string` |
| Integer | Signed `sint64` or unsigned `uint64`, selected explicitly |
| Fractional or arbitrarily large exact number | Decimal literal in JSON number syntax, without conversion through binary floating point |
| Approximate number | Finite IEEE 754 `double` |
| Calendar date and instant | `google.type.Date` with a complete Gregorian date from year 1 to 9999, and `google.protobuf.Timestamp` with nanosecond precision |
| Nested values | `MapValue` and ordered `ArrayValue` |

The Go SDK accepts one JSON object as a string for document writes and converts it to typed values before sending the RPC. Malformed JSON, duplicate keys, and trailing values return `INVALID_ARGUMENT` locally. Integer literals use signed 64-bit when possible, then unsigned 64-bit. Other number literals become exact decimals. JSON strings remain strings. Use typed operations for fields that require an explicit Date, Timestamp, or numeric type. [Go SDK write methods](service-client-release.md#write-and-patch-with-json)

On creation, the two timestamps are equal. An update preserves `create_time` and advances `update_time`. Recreating a deleted key assigns a new creation time. An update-time precondition matches the exact stored `update_time`.

| Limit | Initial value |
| --- | --- |
| Collection name | 1 to 64 bytes |
| Document ID | 1 to 256 bytes |
| Document fields | 256 KiB encoded as a Protobuf MapValue, with at most 32 levels of containers |
| Operations per `Apply` | 1 to 32 |
| Encoded request or response | 4 MiB |
| List and Query page size | 50 by default, up to 100 |

The encoded message limit can cap a batch or page before its operation or document count reaches its limit. A valid Flashlight request can also exceed the [Hitch transaction budget](#storage-engine-boundary) after expansion.

## 2. RPC contract

Expose a unary `DocumentService` in the `flashlight.v1` Protobuf package. Protobuf defines keys, update timestamps, operations, and typed document values. `Put` supplies a `MapValue` for the key in its operation. `Get`, `List`, and `Query` return a `Document` message with its fields at the top level. The Go client uses binary Protobuf over Connect by default.

| RPC | Request | Result |
| --- | --- | --- |
| `Get` | Collection and ID, optional field mask | The document and its timestamps from one linearizable Hitch point read, or `NOT_FOUND` |
| `BatchGet` | Up to 64 keys and an optional field mask | Found documents or missing keys, including duplicates in request order. The SDK can use different shard reads or split a large reply; no common snapshot is promised. |
| `List` | Collection, optional page size, page token, and field mask | A page of documents in ascending byte order by ID, with a token if scanning can continue |
| `Query` | Collection, named secondary index, leading equality values, optional next-field range, page settings, and field projection | A page of matching covering documents in tuple and ID order, with a token if scanning can continue |
| `Apply` | An ordered `batch` of `Put`, `Delete`, and `Check` operations | One atomic result, with a shared update time when the batch contains a `Put` |

### Pagination

Each `List` or `Query` call skips any leading empty Hitch scan pages and returns rows from at most one nonempty shard page. A shard boundary or either response byte limit can end a page early. Continue while the token is nonempty even if the page is short; a continuation may lead to an empty final page. The next call resumes strictly after the last returned ID or tuple and ID. `List` tokens are scoped to a collection; `Query` tokens bind the Keyspace name, manifest, and encoded predicate bounds. Treat both as opaque and discard them on cutover or restore. There is no snapshot across pages. Concurrent changes may cause a walk to miss a document or see it twice if its sort key changes. See [Query and secondary indexes](query.md).

### Field masks

A field mask selects paths from a document's fields. In the Go SDK, use Firestore-style field paths in `sdk.DocumentMask`. Separate path segments with dots. Unquoted segments match `[A-Za-z_][A-Za-z0-9_]*`. Use backticks around other field names, including names containing a dot. Within a quoted segment, `\\` represents a backslash and `` \` `` represents a backtick. An empty path string is invalid. The SDK returns `INVALID_ARGUMENT` for malformed paths before sending a request. [Firestore field path syntax](https://docs.cloud.google.com/firestore/docs/reference/rest/v1/projects.databases.documents#Document)

```go
sdk.DocumentMask{"profile.name", "`profile.name`", "metadata.`risk.score`", "``"}
```

`profile.name` traverses the `profile` map. The quoted form selects a top-level field named `profile.name`. The third path selects `risk.score` inside `metadata`. Flashlight allows a quoted empty segment to address an empty field name. Paths such as `id` and `__name__` select fields of those names. Read the document ID from `Document.Key.ID`.

See the [Go SDK example](../README.md#firestore-style-field-paths) for selecting `id` and `name` with `Get` and using a separate mask for `Patch`.

Direct ConnectRPC clients send each Protobuf `FieldPath` as a list of literal segments. In Connect JSON, use `{"segments":["profile","name"]}` for the nested path and `{"segments":["profile.name"]}` for the literal field. Paths traverse maps. Arrays are selected or replaced as whole values. A mask may have up to 128 paths. Each path has one to 32 segments totaling at most 1,024 UTF-8 bytes, as in index definitions.

`Get`, `BatchGet`, `List`, and `Query` return all fields when the mask is absent. An explicitly empty mask, such as `sdk.DocumentMask{}` or Connect JSON `"mask":{}`, returns only the key and timestamps. Missing fields are omitted. Projection preserves matching, order, and the meaning of a continuation token. The encoded size of projected documents can change where `List` and `Query` pages end. A `BatchGet` response must fit the message size limit.

### Conditional operations

| Operation | Effect |
| --- | --- |
| `Put` | Create or replace the document. An optional update mask assigns selected paths and deletes selected fields omitted from the input. |
| `Delete` | Remove the document. An unconditional delete of a missing document succeeds without writes. |
| `Check` | Require a precondition and leave timestamps, fields, and index entries unchanged. |

A `current_document` precondition on `Operation` accepts either `exists` or an exact `update_time`. Set `exists` to false for create-if-absent. `Put` and `Delete` may omit `current_document`. A partial Put on a missing key starts with an empty field map. The final merged fields must satisfy the same limits as a replacement. Supply a present empty map to delete selected fields without setting any. Update masks reject duplicate and overlapping paths. A present empty update mask preserves all fields and commits the Put's timestamp.

A nested assignment creates any maps it needs along the selected path. If a scalar or array occupies one of those ancestor paths, the new map replaces the entire value. For example, patching `{"settings":{"theme":"dark"}}` at `{"segments":["settings","theme"]}` replaces an existing scalar or array at `settings` with a map containing `theme`. Path segments always name map fields, including strings such as `"0"`.

Apply observes each touched key, including keys without mutations, then evaluates user conditions and computes changes. The single Hitch transaction guards the revision of every observed record, or its absence if missing. A concurrent change can invalidate preparation; Flashlight rereads and recomputes only after a definite conflict, up to three submissions. A successful batch therefore uses conditions and prior data that agree at the transaction's validation point, even when preparation used separate shard reads. Each key can appear at most once. Preconditions that fail or oversized transactions leave no partial writes. A successful batch contains a common `update_time` if it has a Put. Checks do not modify any user records, but a check-only batch still runs a guarded Hitch transaction.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, document value, operation, update time, or page token, or a repeated key in an `Apply` batch |
| `RESOURCE_EXHAUSTED` | A request, response, transaction, or page limit was exceeded; for Apply, reduce the batch if the storage budget is the cause |
| `ALREADY_EXISTS` | An `exists: false` precondition targets an existing key |
| `NOT_FOUND` | A `Get` or a precondition requiring an existing document targets a missing key |
| `ABORTED` | A stale update time or a definite conflict that did not resolve within the retry budget |
| `FAILED_PRECONDITION` | The requested secondary index is not in the manifest |
| `UNAVAILABLE` | The backing service is unavailable, or Apply reports the `CommitOutcomeUnknown` detail |

A lost response or client deadline can leave the outcome unknown even without a detail. Do not retry an uncertain batch automatically. Reconcile against current state, using application-level operation IDs when necessary to distinguish a prior commit from a later writer. After a definite conflict, reread and recompute.

Applications can enforce uniqueness with a keyed reservation and `Put` with `exists: false` in the same batch as the corresponding document. Applications that manage expiry can use a range query on an indexed expiry field and timestamp-checked `Delete` for stale documents.

## 3. Go architecture and persistence

Use the Go standard library for application logic and operations. Flashlight uses the Hitch SDK, ConnectRPC, the Go Protobuf runtime, and the Prometheus client.

| Component | Responsibility |
| --- | --- |
| Document model and application use cases | Express keys, documents, update timestamps, and conditional operation semantics in Go. Define the storage interface where the use cases consume it. |
| `internal/connectapi` | Convert between Protobuf and Go types, apply wire message and response budgets, and map application errors to Connect status codes. |
| `internal/httpserver` | Configure TLS and authorize client identities, apply HTTP request admission and deadlines, expose health probes, and drain the HTTP server. |
| `internal/hitchstore` | Bootstrap the Keyspace, encode storage records, scan ranges, prepare revision-guarded transactions, and translate SDK outcomes. |
| `internal/config` | Define the environment schema and read typed settings for each binary. |
| `server/cmd/` | Assemble the Server, initializer, and readiness probe. Own signals, client lifetimes, and output. |

Keep dependency direction toward the application core. The document layer owns semantics and defines the storage interface. The Connect adapter supplies a projection and byte budget so the storage adapter can paginate without transport-specific logic.

| Logical key bytes | Value |
| --- | --- |
| `00 00` | Versioned JSON manifest containing the immutable index catalog |
| `00 01` | Last assigned Unix microsecond, a signed 64-bit integer stored big-endian; absent before the first Put |
| `01`, collection length and bytes, document ID bytes | Validated binary Protobuf `Document`, including key and both timestamps |
| `03`, collection and index names prefixed with their lengths, ordered typed tuple, ID bytes | Complete covering `Document` from the same commit as the document record |

Initialization scans the entire dedicated Keyspace, including empty shard pages, then uses a guarded create of the manifest. The Server requires a valid manifest version and catalog. The manifest CAS arbitrates concurrent initializers; no other writer may use the namespace. There is no automatic conversion from a local Tarp directory or an older manifest.

Put preserves a document's creation time or assigns it on creation. The next time is the greater of the current wall time in Unix microseconds and the previous high-water time plus one microsecond. The clock revision (or absence) is checked and the clock is written in the same transaction. This preserves freshness within the same database even after process restarts and wall-clock rollback. The clock is a shared write dependency. A process-local admission gate reduces contention; only Hitch revision checks protect against other processes.

Each index mutation removes the prior tuple if it changed or ceased to qualify and writes a new covering row if eligible. The row is refreshed even when the tuple is unchanged. Query verifies each row's key, document metadata, and tuple before projection. It uses no second document lookup and makes no promise that an independent `Get` would still return that version.

### Storage engine boundary

| Owner | Responsibility |
| --- | --- |
| Flashlight | Own document semantics, logical record encodings, index membership and covering rows, optimistic guards, request budgets, RPCs, and application verification after restore. |
| Hitch | Own ordered byte keys, shard reads, revisions, one- or two-phase transaction coordination and recovery, replication, reclamation, and cluster backup and restore. |

Flashlight uses SDK `v0.4.0` and Hitch Protobuf `v0.6.0`, validated with Store `v0.5.0`. Before sending an Apply it enforces at most 128 checks and mutations **combined**, at most 4 MiB of serialized Hitch request including the Keyspace and guards, and at most 16 KiB per key and 512 KiB per value. It never splits a Flashlight Apply into independently committed batches. For example, 21 new documents that each qualify for four indexes use 128 entries: 21 document guards and writes, 84 covering writes, and the clock guard and write. Depending on the bytes, a smaller batch can be rejected.

Application metrics distinguish RPC duration from time and outcomes inside the SDK. Attribute engine issues to the [Hitch contract](https://github.com/anaregdesign/hitch/blob/v0.5.0/docs/rpc-contract.md) rather than assuming a local storage phase. When reporting an upstream gap, include the Store and SDK versions, topology, representative workload, and the measured result or required guarantee.

## 4. Deployment and recovery

The server binds to loopback by default. For a deployment with separate application hosts, configure the listener through the [environment](configuration.md) and use [mutual TLS](mutual-tls.md) on a private network restricted to the authorized application hosts. Keep document bodies, document identifiers, and credentials out of logs. Limit operating-system access to the database and backup directories.

Run `flashlight-init` against a new, empty Keyspace. The Server opens that manifest and samples it to determine readiness; a transient Hitch outage need not terminate the Server. Readiness is not a proof that every shard is healthy. Use the [operations guide](operations.md) for safe cutover, Hitch quiesced backup and restore, and application checks. Flashlight has no online Admin service and no local backup or compaction commands.

## 5. Formal model and verification

[`formal/Flashlight.lean`](../formal/Flashlight.lean) models storage invariants and the boundary rules for Query and benchmark acceptance. CI runs `lake build` with the pinned toolchain and treats proof warnings as errors.

| Model result | Implementation and regression |
| --- | --- |
| Matching revisions (including absence) imply that observed values agree at the validation cut. Separate reads can otherwise mix cuts. | `prepare` guards all touched keys and the clock on Put; `TestCheckOnlyRejectsMixedReadCuts` interleaves a writer between observations. |
| Stale or over-budget plans cannot publish. An unknown outcome can leave either the old or the complete new image; not a partial one. | `validateBatch`, one SDK `Apply`, and no replay after `ErrUnknownCommit`. Go regressions cover entry and byte limits and a lost acknowledgment; the live check crosses the logical split and checks the 128-entry boundary. |
| Publication preserves covering rows, including bodies and timestamps. Puts share a fresh timestamp; batches without Puts leave the clock unchanged. | `updateIndexes` and guarded clock planning; focused tests exercise unchanged tuples, moves, deletion, and clock rollback across reopen. |
| Equal ordered bounds form an empty half-open range, while reversed bounds or invalid continuations are errors. | Query validates typed operands and the cursor before choosing whether to scan. The model assumes that validated operands are already mapped to their canonical order keys. |
| An observed counter decrease or process start change invalidates a benchmark, regardless of later observations. A new counter series is not rejected for its first value. | The reporter validates each series' observations before marking the capture complete. The model assumes ordered, per-series samples from the measurement interval; it does not detect unobserved events. |

The model assumes Hitch implements atomic guarded Apply in one Keyspace and that a live revision identifies the same value at its key within a cluster incarnation. It assumes exclusive Flashlight ownership of the namespace, a consistent starting image, distinct operation keys, and already-validated bodies (including merged patches). Request sizes are supplied by the actual encoder; Lean does not model Protobuf byte encoding, scalar ordering, network failures, Hitch replication, backup integrity, or the Go implementation itself. Unit and live integration tests check the implementation boundary, not the absence of all bugs.
