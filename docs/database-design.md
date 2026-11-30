# Flashlight Database Design

Flashlight is a server-side document database written in Go. The single-node service runs one database process backed by Tarp. Applications connect to it through ConnectRPC using Protocol Buffers.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** The application contract, Protobuf schema, storage encoding, and recovery artifacts can change in every release.

## 1. Document model

One Flashlight instance serves one logical database. The pair `(collection, id)` identifies a document. Both components are case-sensitive ASCII strings made up of letters, digits, periods, underscores, tildes, and hyphens. Clients assign IDs. A successful `Put` implicitly establishes the collection if needed.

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
| List page size | 50 by default, up to 100 |

The encoded message limit can cap a batch or page before its operation or document count reaches its limit.

## 2. RPC contract

Expose a unary `DocumentService` in the `flashlight.v1` Protobuf package. Protobuf defines keys, update timestamps, operations, and typed document values. `Put` supplies a `MapValue` for the key in its operation. `Get`, `List`, and `Query` return a `Document` message with its fields at the top level. The Go client uses binary Protobuf over Connect by default.

| RPC | Request | Result |
| --- | --- | --- |
| `Get` | Collection and ID, optional field mask | The document and its timestamps from a committed state, or `NOT_FOUND` |
| `BatchGet` | Up to 64 keys and an optional field mask | Found documents or missing keys, in request order, from one snapshot |
| `List` | Collection, optional page size, page token, and field mask | A page of documents in ascending byte order by ID, with a token when more results exist |
| `Query` | Collection, named secondary index, leading equality values, optional next-field range, page settings, and field projection | A page of matching documents in index tuple and ID order, with a token when more results exist |
| `Apply` | An ordered `batch` of `Put`, `Delete`, and `Check` operations | One atomic result, with a shared update time when the batch contains a `Put` |

### Pagination

Each `List` call reads one Tarp snapshot and releases it before responding. An unused collection returns an empty page. A page may contain fewer documents than requested to stay within the response size limit. The next page starts strictly after the last returned ID. Treat page tokens as opaque and bind them to the collection. A sequence of pages can reflect operations committed between calls. `Query` applies the same page budgets and binds its token to the index generation and predicate. See [Query and secondary indexes](query.md) for the search and maintenance contracts.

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

Every precondition is evaluated against the same committed state. If any precondition fails, the entire request fails without applying changes. A request can span collections, and each key can appear at most once per request. A successful batch with mutations becomes visible atomically, and Flashlight acknowledges it after durable commit. The response contains the shared `update_time` when the batch includes a Put. A batch with only Deletes or Checks omits that field. A check-only batch performs no storage write. Each read observes committed state at a point during the request and includes batches completed before the read began.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, document value, operation, update time, or page token, or a repeated key in an `Apply` batch |
| `RESOURCE_EXHAUSTED` | A size, operation-count, or page-size limit was exceeded |
| `ALREADY_EXISTS` | An `exists: false` precondition targets an existing key |
| `NOT_FOUND` | A `Get` or a precondition requiring an existing document targets a missing key |
| `ABORTED` | The expected update time differs from the current update time |
| `FAILED_PRECONDITION` | The requested ready secondary index is unavailable |
| `UNAVAILABLE` | The service is recovering or cannot confirm the outcome of a commit. Mark an unknown commit outcome explicitly when the service can report it. |

A lost response or client deadline can leave the outcome unknown. The caller can use `Get` to reconcile the affected state before deciding whether to submit a new batch. After an update-time conflict, read the current state before recomputing an operation.

Applications can enforce uniqueness with a keyed reservation and `Put` with `exists: false` in the same batch as the corresponding document. Applications that manage expiry can use a range query on an indexed expiry field and timestamp-checked `Delete` for stale documents.

## 3. Go architecture and persistence

Use the Go standard library for application logic and operations. Flashlight uses Tarp, ConnectRPC, the Go Protobuf runtime, and the Prometheus client.

| Component | Responsibility |
| --- | --- |
| Document model and application use cases | Express keys, documents, update timestamps, and conditional operation semantics in Go. Define the storage interface where the use cases consume it. |
| `internal/connectapi` | Convert between Protobuf and Go types, apply wire message and response budgets, and map application errors to Connect status codes. |
| `internal/httpserver` | Configure TLS and authorize client identities, apply HTTP request admission and deadlines, expose health probes, and drain the HTTP server. |
| `internal/tarpstore` | Initialize the database, encode storage keys, read committed snapshots, and validate and commit batches while holding the mutation lock. Apply online maintenance to the open handle and perform offline recovery. |
| `internal/admin` and `internal/adminapi` | Admit, run, and record authorized Admin jobs. Translate between the job model and Protobuf. |
| `internal/config` | Define the environment schema and read typed settings for each binary. |
| `server/cmd/` | Assemble the serving process and the dedicated recovery tools. Own process signals, resource lifetimes, and output. |

Keep dependency direction toward the application core. The application owns its operations and indexing rules. Its typed fields use the generated Protobuf value model shared by Connect and Tarp. The command assembles the service with explicit constructor calls. It passes handlers and health callbacks to the HTTP server, and the Connect adapter supplies the response byte budget to the document service. This lets the application and storage layers apply pagination without depending on the wire encoding.

One process owns a Tarp directory. Use a document key prefix and length-prefixed collection component followed by the ID bytes. This gives each collection a contiguous key range and preserves ID order within it. Bind a typed Tarp view whose values are `*flashlightv1.Document`. Its codec serializes and validates the complete Document, including its key and timestamps. Tarp performs its own storage checks at startup. Flashlight applies the current Document codec when accessing a record, so an older encoding can fail at that point. Initialize a fresh target database and transfer documents explicitly when crossing storage formats.

Point reads and ordered collection scans use the typed view. A query walks index keys and reads the corresponding typed Documents from the same snapshot. Read projections select fields from those Documents and reduce the response size. Update-time preconditions compare the timestamp on the typed stored Document.

For `Apply`, serialize condition evaluation and publication under one mutation lock. Read and check the affected keys before publishing a Tarp `WriteBatch` with one call to `Apply`. Encode Document mutations with the same codec used by the typed view. Put Document, index, and timestamp metadata mutations into that batch. Tarp publishes the batch atomically. The Flashlight mutation lock makes the earlier condition checks part of the same operation. The store assigns one timestamp to all successful Puts in a batch. It selects the greater of the current wall time and one microsecond after the last assigned timestamp. The first committed batch with a Put creates the high-water timestamp. Each later Put batch advances it atomically with the documents, so reopening or a clock rollback cannot make old conditions match a new version. Use Tarp's B+tree mode and a short-lived snapshot for each ordered list call.

Treat a Tarp `Committed` outcome as committed even if the storage operation also reports an error. Fence the handle when a commit is unknown or Tarp reports `ErrUnhealthy`. An unknown commit returns `UNAVAILABLE` with `CommitOutcomeUnknown`. Newly started valid RPCs return `UNAVAILABLE` while fenced. Restart the process against the existing directory to recover before resuming service.

See the [Tarp batch implementation](https://github.com/anaregdesign/tarp/blob/483b40e/write_batch.go), [Tarp durability model](https://github.com/anaregdesign/tarp/blob/483b40e/docs/durability.md), and [Connect protocol](https://connectrpc.com/docs/protocol/).

### Storage engine boundary

| Owner | Responsibility |
| --- | --- |
| Flashlight | Own the document model, typed value and update time rules, RPC contracts, and the logical encoding of keys and values. Decide which keys to read, which ranges to scan, and which mutations must commit together. Evaluate document preconditions and translate storage outcomes into RPC results and service recovery behavior. Own maintenance operations and their policy, including when to stop the service and how to resume after restore. |
| Tarp | Own the embedded ordered key-value engine and its physical files, exclusive directory lease, atomic durable batches and their outcomes, committed snapshots, and point and range reads over byte keys. Provide crash recovery, compaction and space reclamation, and backup, verification, and restore primitives. |

For Query and secondary indexes, Flashlight owns field extraction, index definitions, key layout, build and publication, query bounds, and cursors. It groups document and index mutations into one Tarp batch and reads index keys and document values from the same Tarp snapshot. Tarp supplies the atomicity, ordering, and read consistency for those operations.

Backup verification from Tarp describes the stored key-value records. Flashlight owns document-level checks after restore and any document counts it reports. A Tarp live-key count can include index entries, index metadata, and the write-time high-water mark once a Put has committed.

When Flashlight needs a missing storage-engine capability or finds a performance limitation attributable to Tarp, open or reuse an [upstream Tarp Issue](https://github.com/anaregdesign/tarp/issues) and link it from the originating Flashlight Issue. Capture the required behavior, the pinned Tarp version, and a reproducer or representative workload where available. For performance, distinguish time spent in Tarp from RPC handling, Flashlight lock wait, key encoding, and excess work caused by Flashlight's access pattern. Include the observed result and the target that the workload needs.

## 4. Deployment and recovery

The server binds to loopback by default. For a deployment with separate application hosts, configure the listener through the [environment](configuration.md) and use [mutual TLS](mutual-tls.md) on a private network restricted to the authorized application hosts. Keep document bodies, document identifiers, and credentials out of logs. Limit operating-system access to the database and backup directories.

Set `FLASHLIGHT_DATA_DIR` to the intended directory and run `flashlight-init` to initialize it. The Server opens an existing database and refuses an absent or empty directory. A terminal storage fence starts a drain and exits with an error for the supervisor to restart the process. See the [operations guide](operations.md) for readiness, request limits, backup verification, and restart procedures.

Use the Admin API to back up the running database. Restore a verified backup into a new directory with the dedicated offline tool and validate it before serving it. After restoration, clients discard pre-restore update timestamps, page tokens, and unresolved operations. Reconcile application state against the backup cutoff before opening traffic.

## 5. Acceptance criteria

| Area | Scenarios |
| --- | --- |
| Document API | Verify input limits, typed Document round trips, ordered pagination, cross-collection batch atomicity, and one winner among competing timestamp-checked operations. |
| Secondary indexes | Verify compound query bounds, ordered cursors, atomic document and index updates, online generation builds, and recovery. |
| Durability | Verify recovery after interruption before and after commit, including loss of the response. |
| Maintenance | Verify online backup, offline verification and restore, capacity reclamation, and survival of live documents and update timestamps through compaction. |

Replication and automatic expiration are outside the single-node scope.
