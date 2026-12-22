# Flashlight Namespace Design

Flashlight serves typed documents over ConnectRPC. Each Server uses the public Hitch Go SDK to access one dedicated Keyspace per registered namespace on a shared Hitch Store cluster. The Server does not open or own a local namespace.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** The application contract, Protobuf schema, storage encoding, and recovery artifacts can change in every release.

## 1. Document model

One Flashlight Keyspace is one logical namespace. Every request selects exactly one [namespace](#namespace-routing). The tuple `(namespace, collection, id)` identifies a document. Collection and ID are case-sensitive ASCII strings made up of letters, digits, periods, underscores, tildes, and hyphens. Clients assign IDs. A successful `Put` implicitly establishes the collection if needed.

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

On creation, the two timestamps are equal. An update preserves `create_time` and advances `update_time`. Recreating a deleted key assigns a new creation time. An update-time precondition matches the exact stored `update_time` on a live document. Compare times only for the same key in one uninterrupted namespace history. Different keys can have equal times or advance in different orders. Do not use them as a change feed cursor, transaction identifier or namespace-wide ordering.

| Limit | Initial value |
| --- | --- |
| Namespace name | 1 to 64 ASCII bytes matching `^[0-9A-Za-z][0-9A-Za-z._/-]{0,63}$` |
| Collection name | 1 to 64 bytes |
| Document ID | 1 to 256 bytes |
| Document fields | 256 KiB encoded as a Protobuf MapValue, with at most 32 levels of containers |
| Operations per `Apply` | 1 to 32 |
| Encoded request or response | 4 MiB |
| List and Query page size | 50 by default, up to 100 |

The encoded message limit can cap a batch or page before its operation or document count reaches its limit. A valid Flashlight request can also exceed the [Hitch transaction budget](#storage-engine-boundary) after expansion.

## 2. RPC contract

Flashlight exposes `DocumentService` with seven unary RPCs and one server stream in its only Protobuf namespace, `flashlight.v1`. The schema evolves in place, including breaking changes. The namespace is independent of Go module tags and storage format identifiers. Protobuf defines keys, update timestamps, operations, and typed document values. `Put` supplies a `MapValue` for the key in its operation. `Get`, `List`, and `Query` return a `Document` message with its fields at the top level. The Go client uses binary Protobuf over Connect by default.

| RPC | Request | Result |
| --- | --- | --- |
| `Get` | Collection and ID, optional field mask | The document and its timestamps from one linearizable Hitch point read, or `NOT_FOUND` |
| `BatchGet` | Up to 64 keys and an optional field mask | Found documents or missing keys, including duplicates in request order. The SDK can use different shard reads or split a large reply; no common snapshot is promised. |
| `List` | Collection, optional page size, page token, and field mask | A page of documents in ascending byte order by ID, with a token if scanning can continue |
| `Query` | Collection, named secondary index, leading equality values, optional next-field range, page settings, field projection and eventual-read consent for asynchronous indexes | A page of matching covering documents in tuple and ID order, with a token if scanning can continue |
| `Apply` | An ordered `batch` of `Put`, `Delete`, and `Check` operations | One atomic result, with a shared update time when the batch contains a `Put` |
| `Count` | Collection, index with materialized counts and complete typed tuple | Eventually consistent number of matching projected documents |
| `WatchChanges` | Consumer, partition and optional initial `require_origin` | Stream of contiguous deliveries, empty readiness or heartbeat frames, or an explicit retention gap |
| `AckChanges` | Consumer, partition and token from a nonempty delivery | New exclusive acknowledged position for that Group and partition |

The Server [admits streams and unary requests separately](configuration.md#http-limits-and-deadlines). The verified Document client URI selects the Group for WatchChanges and AckChanges. The Server never accepts a Group from a request. See [delivery and retry semantics](changes.md#consume-changes).

### Go SDK types

Applications import `github.com/anaregdesign/flashlight/sdks/go`. The SDK exposes [type aliases](../sdks/go/protobuf.go) for typed document values, query operands, the null enum, concrete `oneof` variants, date and timestamp messages, and the `CommitOutcomeUnknown` error detail. For example, `sdk.Scalar` and the generated `pb.Scalar` are identical Go types. Using the SDK name adds no conversion, copy or allocation.

Flashlight maintains the generated contract in its independent `pb` module. The SDK uses the generated client internally. The Server uses the same contract directly for RPC handling, document validation and storage encoding. Neither module needs to depend on the other. The aliases leave the RPC protocol and stored bytes unchanged.

### Pagination

Each `List` or `Query` call skips any leading empty Hitch scan pages and returns rows from at most one nonempty shard page. A shard boundary or either response byte limit can end a page early. Continue while the token is nonempty, even on an empty page. List examines at most the requested page size in physical document rows. It consumes deletion markers without returning documents, so its token can encode the ID of a deleted key. It resumes strictly after the last consumed ID, leaving any live row that exceeded the response budget for the next call. Query resumes after the last returned tuple and ID. `List` tokens are scoped to a Namespace, its initialization history and collection; `Query` tokens bind the Keyspace name, manifest, and encoded predicate bounds. Treat both as opaque and discard them on cutover or restore. There is no snapshot across pages. Concurrent changes may cause a walk to miss a document or see it twice if its sort key changes. See [Query and secondary indexes](query.md).

### Field masks

A field mask selects paths from a document's fields. In the Go SDK, use Firestore-style field paths in `sdk.DocumentMask`. Separate path segments with dots. Unquoted segments match `[A-Za-z_][A-Za-z0-9_]*`. Use backticks around other field names, including names containing a dot. Within a quoted segment, `\\` represents a backslash and `` \` `` represents a backtick. An empty path string is invalid. The SDK returns `INVALID_ARGUMENT` for malformed paths before sending a request. [Firestore field path syntax](https://docs.cloud.google.com/firestore/docs/reference/rest/v1/projects.namespaces.documents#Document)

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

Each Apply attempt reads every touched key from Hitch with `BatchGetKeys`, including keys without mutations. It then evaluates user conditions and computes changes. The single Hitch transaction guards the revision of every observed record, or its absence if missing. If a submission encounters a definite conflict, Flashlight reads again and recomputes the changes. The limit is three submissions. A successful batch therefore uses conditions and prior data that agree at the transaction's validation point, even when preparation used separate shard reads. Each key can appear at most once. Preconditions that fail or oversized transactions leave no partial writes. A successful batch contains a common `update_time` if it has a Put. Checks do not modify any user records, but a check-only batch still runs a guarded Hitch transaction.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, document value, operation, update time, page token, count tuple or subscription, or a repeated key in an `Apply` batch |
| `RESOURCE_EXHAUSTED` | A stream or unary admission pool is full, or a request, response, transaction or page exceeded its limit |
| `ALREADY_EXISTS` | An `exists: false` precondition targets an existing key |
| `NOT_FOUND` | A `Get` or a precondition requiring an existing document targets a missing key |
| `ABORTED` | A stale update time, an unresolved transaction conflict, or a consumer assignment or ACK conflict |
| `FAILED_PRECONDITION` | An index, materialized count or feed is unavailable, or an asynchronous Query lacks explicit consent |
| `PERMISSION_DENIED` | A caller lacks access to the Document API or has no verified change Group for WatchChanges or AckChanges |
| `UNAVAILABLE` | The backing service is unavailable, or Apply reports the `CommitOutcomeUnknown` detail |

A lost response or client deadline can leave an unknown commit outcome even without a detail. Never replay the batch. Reconcile against current state, using application-level operation IDs when necessary to distinguish a prior commit from a later writer. After a definite conflict, reread and recompute.

Applications can enforce uniqueness with a keyed reservation and `Put` with `exists: false` in the same batch as the corresponding document. Applications that manage expiry can use a range query on an indexed expiry field and timestamp-checked `Delete` for stale documents.

## 3. Go architecture and persistence

Use the Go standard library for application logic and operations. Flashlight uses the Hitch SDK, ConnectRPC, the Go Protobuf runtime, and the Prometheus client.

| Component | Responsibility |
| --- | --- |
| `sdks/go/direct/document` | Express keys, documents, update timestamps, and conditional operation semantics in Go. Define the storage interface where the use cases consume it. |
| `sdks/go/direct/internal/connectapi` | Convert between Protobuf and Go types, apply wire message and response budgets, and map application errors to Connect status codes. |
| `server/internal/httpserver` | Configure TLS and authorize client identities, apply HTTP request admission and deadlines, and drain the HTTP server. |
| `server/internal/health` | Serve anonymous HTTP probes on a dedicated listener. |
| `sdks/go/direct/hitchstore` | Bootstrap the Keyspace, encode storage records, scan ranges, prepare revision-guarded transactions, and translate SDK outcomes. |
| `server/internal/config` | Define the environment schema and read typed settings for each binary. |
| `server/cmd/` | Assemble the Server, initializer, projection worker, subscription manager and rebuild command. Own signals, client lifetimes, and output. |

Keep dependency direction toward the application core. The document layer owns semantics and defines the storage interface. The Connect adapter supplies a projection and byte budget so the storage adapter can paginate without transport-specific logic.

| Logical key bytes | Value |
| --- | --- |
| `00 00` | JSON manifest containing the immutable index catalog and optional change feed |
| `01`, collection length and bytes, document ID bytes | Validated binary Protobuf `Document` or a deletion marker consisting of byte `00` and the last update time as eight signed big-endian Unix microsecond bytes |
| `03`, collection and index names prefixed with their lengths, ordered typed tuple, ID bytes | Complete covering `Document` from the primary commit for a synchronous index or the last reconciliation for an asynchronous one |
| `04`, same suffix as the primary key | Last projected live document, absent after reconciliation of a deletion |
| `05`, same index and typed tuple as a covering key without the ID | Positive unsigned 64-bit big-endian materialized count, absent for zero |

Initialization scans the entire dedicated Keyspace, including empty shard pages, then uses a guarded create of the manifest. The Server requires valid index and feed definitions. Manifest version 5 has no cleanup policy. Version 6 requires a nonempty, immutable list of [Document TTL](document-ttl.md) collections. Both use the same storage codec. Each initializer generates a fresh random history identifier persisted in that manifest. List and Query bind continuations to that initialized history across replicas. Reject any other version before serving requests. The manifest CAS arbitrates concurrent initializers; no other writer may use the namespace. There is no automatic conversion from a local Tarp directory or an older manifest.

### Independent writes and document history

For [#79](https://github.com/anaregdesign/flashlight/issues/79), the unit of coordination is one exact `(collection, id)`. Within the HTTP admission bound, a Server claims **all** keys of an Apply (including checks) together or waits with no claims. A short mutex protects the claim table. No mutex spans a read, write or wait. A conflicting waiter rechecks after an owner finishes and may exit on cancellation. Claims cover every attempt and are released on all exits. This policy permits independent submissions and makes no FIFO guarantee. Servers share no lock state and retain no document observations across requests. Correctness depends on the single guarded Hitch transaction.

Each observed document key is in exactly one state.

| Stored state | Public result | Prior time | Hitch guard |
| --- | --- | --- | --- |
| No row | Missing | `minTime - 1` | Absence |
| Valid Document | Found | `update_time` | Row revision |
| Valid deletion marker | Missing | Retained last update | Row revision |

1. Verify each observation and evaluate all preconditions in operation order. An exact time never matches a missing document. An invalid key, revision or stored value aborts preparation. Marker prefix zero cannot start a valid Protobuf field. Reject malformed markers and markers in covering rows.
2. With at least one Put, sample the UTC wall clock once per preparation and assign all Puts `max(wallMicros, 1 + max(prior[k] for k in PutKeys))`. Reject a wall year outside 1 through 9999 with `UNAVAILABLE`. Reject an exhausted Put target (`253402300799999999`) with `RESOURCE_EXHAUSTED`. Check and Delete targets never contribute. With no Put, skip the clock entirely and return no time.
3. Preserve creation time on live updates. Creation and recreation set both timestamps to the assigned time. A patch on a missing key starts from empty fields. Replace a deleted live document with a marker **at its own key** and remove its synchronous index rows. Deleting a missing document makes no mutation. Never expire markers within a history. One key and nine value bytes plus storage overhead remain per deleted ID until recreation. Plan for this space and extra List pages on delete-heavy collections.
4. Submit all guards, primary mutations, synchronous index changes and any [change publications](changes.md#consume-changes) together. Validate asynchronous tuple limits on the write path even though worker transactions maintain those rows. On a definite conflict, discard the whole plan and read again under the same claims. At most three submissions are allowed. Cancellation before dispatch abandons that attempt. After dispatch, validate the [Hitch reply](storage-contracts.md#apply) against the physical transaction. Never replay a batch with an unknown commit outcome.

Initialization, foreground Apply and projection share the same reply checks. A successful reply contains a nonempty revision exactly when the transaction includes a physical Put. A deletion marker requires a revision even when the public Delete returns no update time. A failed check must identify a zero-based index below the submitted check count. A missing or inconsistent reply leaves an unknown commit outcome.

A single Put with no synchronous indexes reads one key and sends one check and one mutation on that key. An attached publication uses the same key and leaves the request eligible for Hitch 1PC. Synchronous index writes and multi-key batches can still require 2PC. For disjoint keys, synchronous covering keys are also disjoint because each includes the collection and the document ID. With fixed per-request clock samples, either commit order has identical effects on these records. Topic offsets and shared materialized counters fall outside this commutativity claim. Actual latency and throughput depend on workload and placement.

Each synchronous index mutation removes the prior tuple if it changed or ceased to qualify and writes a new covering row if eligible. The row is refreshed even when the tuple is unchanged. Query verifies each row's key, document metadata, and tuple before projection. It uses no second document lookup and makes no promise that an independent `Get` would still return that version.

An enrolled mutation attaches an explicit publication using the encoded primary key. The nine-byte payload is a deletion flag (zero for Put, one for Delete) followed by the document's signed microsecond update time in big-endian order. Hitch supplies identity, partition offsets and durable Group progress. The projection worker uses each notice as a request to read current state. It validates the primary, shadow and affected counters together and updates the asynchronous covering rows, shadow and counts in a guarded decision per batch of distinct documents. All changes for each document stay together. See [projection invariants](projection-engine.md) and [the managed pipeline](projection-pipeline.md).

### Namespace routing

The Server reads `FLASHLIGHT_NAMESPACES` once. Logical names follow the [Namespace contract](namespace.md). For example, `flint` resolves to `flashlight.flint`. An empty array, duplicate, invalid name, unavailable Keyspace or invalid manifest prevents startup before the listener opens. Each replica opens the same set using one shared Hitch SDK client. It constructs one document service per manifest. Readiness and the manifest health gauge require successful checks for every registered namespace.

All eight DocumentService requests carry a required `namespace` string. An omitted, empty or malformed name returns `INVALID_ARGUMENT`. Any valid name outside the registry returns `NOT_FOUND`. Requests never initialize storage. There is no default, wildcard or cross-namespace BatchGet, Apply, transaction, query or watch. Document keys are relative to the selected namespace. Reuse page tokens and acknowledgements only in their original namespace and scope. Pagination and shard reads do not share a snapshot. Never replay a batch with an unknown commit outcome.

Document identities share access to all registered namespaces. Existing route permissions and change Group bindings still apply across the endpoint. Any shared Group name must be provisioned on each feed where it is used. Only share an endpoint among mutually trusted applications. Namespace names provide no access control.

Initialize each empty Keyspace separately with `FLASHLIGHT_NAMESPACE`, its indexes and optional feed. Provision Hitch messaging before cluster bootstrap. Use a shared worker pool for all registered Namespaces. Scope each maintenance command to a single Namespace. To add a namespace, initialize it, update all replica configurations and restart them before directing traffic to it. Removing a name from the registry leaves its data intact.

### Storage engine boundary

| Owner | Responsibility |
| --- | --- |
| Flashlight | Own document semantics, logical record encodings, index membership and covering rows, optimistic guards, request budgets, RPCs, and application verification after restore. |
| Hitch | Own ordered byte keys, shard reads, revisions, one- or two-phase transaction coordination and recovery, replication, reclamation, and cluster backup and restore. |

The [selected Hitch SDK route](hitch.md) is resolved when constructing a client. Storage and subscription management use only the SDK for KV requests (`hitch.ApplyRequest`) and administrative requests (`hitch.ClusterControlRequest`). Hitch Protobuf is an indirect dependency through the SDK. See [module versions](../README.md#go-module-releases).

Before sending an Apply, Flashlight enforces at most 128 checks and mutations **combined**, at most 4 MiB of serialized Hitch request including the Keyspace, guards and any publications, and at most 16 KiB per key and 512 KiB per value. Each enrolled mutation contributes one nine-byte publication, within Hitch's separate limit of 128 publications. The serialized request budget includes these publications. Flashlight never splits an Apply into independently committed batches. For example, 21 new documents that each qualify for four synchronous indexes use 126 entries (21 guards, 21 document writes and 84 covering writes). Two additional Check operations reach exactly 128. Depending on the bytes, a smaller batch can be rejected.

Application metrics distinguish RPC duration from time and outcomes inside the SDK. Attribute engine issues to the [Hitch contract](https://github.com/anaregdesign/hitch/blob/v0.23.1/docs/rpc-contract.md) rather than assuming a local storage phase. When reporting an upstream gap, include the Store and SDK versions, topology, representative workload, and the measured result or required guarantee.

## 4. Deployment and recovery

The Server binds to loopback by default and requires [mutual TLS](mutual-tls.md) on every address. For separate application hosts, configure the listener through the [environment](configuration.md) and restrict network access to authorized hosts. Keep document bodies, document identifiers, and credentials out of logs. Limit operating-system access to the namespace and backup directories.

Run `flashlight-init` against a new, empty Keyspace. The Server opens that manifest and revalidates it on readiness probes. A transient Hitch outage need not terminate the Server. Readiness is not a proof that every shard is healthy. Use the [operations guide](operations.md) for safe cutover, Hitch online backup and restore, and application checks. Flashlight has no online Admin service and no local backup or compaction commands.

## 5. Formal model and verification

[`formal/Flashlight.lean`](../formal/Flashlight.lean) models storage invariants and the boundary rules for Query and benchmark acceptance. CI runs `lake build` with the pinned toolchain and treats proof warnings as errors. See the [storage contracts](storage-contracts.md) for the shared Glossary, proof audit and differential tests.

| Model result | Implementation and regression |
| --- | --- |
| Matching revisions (including absence) imply that observed values agree at the validation cut. Separate reads can otherwise mix cuts. | `prepare` guards every touched key, including missing keys with markers. `TestCheckOnlyRejectsMixedReadCuts` interleaves a writer between observations. |
| A guarded plan agrees with the records at validation for the same clock sample (`validated_plan_matches_live`). | `TestApplyReadsHitchAfterLocalAndPeerWrites` checks consecutive writes. `TestLiveHitchPeer` interleaves a tuple move, a masked update and an update-time guard across two Servers. |
| Stale or over-budget plans cannot publish. An unknown commit outcome can leave either the old or the complete new image. | `validateBatch`, one SDK `Apply`, and no replay after `ErrUnknownCommit`. Go regressions cover entry and byte limits and a lost acknowledgment; the live check crosses the logical split and checks the 128-entry boundary. |
| Primary publication preserves synchronous covering rows, including bodies and timestamps. Puts advance beyond their own prior times, including after deletion. Disjoint requests commute for fixed wall samples. | `updateIndexes` and guarded document preparation. Tests exercise parallel submissions, unchanged tuples, moves, deletion and recreation during clock rollback across reopen. |
| [Streaming delivery](projection-engine.md#external-streaming-delivery) keeps unacknowledged offsets available within retention and bounds admission separately from unary calls. | [Lean stream model](../formal/Watch.lean) and [SDK tests](../sdks/go/changes_test.go) cover early ACK, disconnects, reassignments and cancellation. |
| [Asynchronous projection](projection-engine.md) preserves the relationship between shadow, covering rows and counts. Reconciliation is idempotent and a complete sweep after quiescence repairs missed updates. | [Lean projection model](../formal/Projection.lean), guarded worker tests, and [live change and rebuild tests](../server/integration/changes_test.go). |
| [Background operations](projection-operations.md) join results and stop before ACK on an unknown commit outcome, bound admission and preserve progress across assignment changes and interrupted repairs. | [Operations](../formal/Operations.lean), [Governor](../formal/Governor.lean), [Assignment](../formal/Assignment.lean) and [Rebuild](../formal/Rebuild.lean) are default Lean build targets. Go tests inject delivery, guard, cancellation, sampling and checkpoint failures. |
| Equal ordered bounds form an empty half-open range, while reversed bounds or invalid continuations are errors. | Query validates typed operands and the cursor before choosing whether to scan. The model assumes that validated operands are already mapped to their canonical order keys. |
| An observed counter decrease or process start change invalidates a benchmark, regardless of later observations. A new counter series is not rejected for its first value. | The reporter validates each series' observations before marking the capture complete. The model assumes ordered, per-series samples from the measurement interval; it does not detect unobserved events. |

The `disjoint_physical_accesses` and `unindexed_put_one_key` proofs bound shared key dependencies. The `disjoint_apply_commutes` proof holds for fixed clock samples. These claims concern primary and synchronous index records. They exclude relay ordering, worker transactions and counter contention. Measure wall time separately using a fixed topology and workload.

The model assumes Hitch implements atomic guarded Apply in one Keyspace and that a live revision identifies the same value at its key within a cluster incarnation. It assumes exclusive Flashlight ownership of the namespace, a consistent starting image, distinct operation keys, and already-validated bodies (including merged patches). Request sizes are supplied by the actual encoder; Lean does not model Protobuf byte encoding, scalar ordering, network failures, Hitch replication, backup integrity, or the Go implementation itself. Unit and live integration tests check the implementation boundary, not the absence of all bugs.
