# Flashlight Database Design

Flashlight is a server-side document database written in Go. The single-node service runs one database process backed by Tarp. Applications connect to it through ConnectRPC using Protocol Buffers.

## 1. Document model

One Flashlight instance serves one logical database. The pair `(collection, id)` identifies a document. Both components are case-sensitive ASCII strings made up of letters, digits, periods, underscores, tildes, and hyphens. Clients assign IDs. A successful `Put` implicitly establishes the collection if needed.

The document body is a single UTF-8 JSON object. Flashlight validates the object, rejects duplicate member names and trailing JSON values, and preserves the original bytes, including large integer literals. Applications own document schemas and field meanings. Flashlight stores a separate, server-generated `revision` for each version. Revisions are 16 opaque bytes. Clients use them for equality checks. Each successful `Put` gets a fresh revision, including when inserting a key removed by `Delete`.

| Limit | Initial value |
| --- | --- |
| Collection name | 1 to 64 bytes |
| Document ID | 1 to 256 bytes |
| JSON body | 256 KiB with a maximum nesting depth of 32 levels |
| Operations per `Apply` | 1 to 32 |
| Encoded request or response | 4 MiB |
| List page size | 50 by default, up to 100 |

The encoded message limit can cap a batch or page before its operation or document count reaches its limit.

## 2. RPC contract

Expose a unary `DocumentService` in the `flashlight.v1` Protobuf package. Protobuf defines keys, revisions, operations, and results. Document bodies are `bytes` fields containing JSON. The Go client uses binary Protobuf over Connect.

| RPC | Request | Result |
| --- | --- | --- |
| `Get` | Collection and ID | The document and its revision from a committed state, or `NOT_FOUND` |
| `List` | Collection, optional page size, optional page token | A page of documents in ascending byte order by ID, with a token when more results exist |
| `Query` | Collection, named secondary index, leading equality values, optional next-field range and page settings | A page of matching documents in index tuple and ID order, with a token when more results exist |
| `Apply` | An ordered list of `CheckRevision` and conditional `Put` and `Delete` operations | One atomic result, with new revisions for `Put` operations in input order |

### Pagination

Each `List` call reads one Tarp snapshot and releases it before responding. An unused collection returns an empty page. A page may contain fewer documents than requested to stay within the response size limit. The next page starts strictly after the last returned ID. Treat page tokens as opaque and bind them to the collection. A sequence of pages can reflect operations committed between calls. `Query` applies the same page budgets and binds its token to the index generation and predicate. See [Query and secondary indexes](query.md) for the search and maintenance contracts.

### Conditional operations

| Operation | Precondition | Change |
| --- | --- | --- |
| `Put` with `if_absent` | The key is absent | Insert the supplied body and assign a revision |
| `Put` with `expected_revision` | The key exists and has the expected revision | Replace the entire body and assign a new revision |
| `Delete` | The key exists and has the expected revision | Remove the document |
| `CheckRevision` | The key exists and has the expected revision | Leave the document, revision, and index entries unchanged |

Each `Put` specifies exactly one condition. The Go SDK submits single-operation `Put` and `Delete` methods through `Apply`.

Every precondition is evaluated against the same committed state. If any precondition fails, the entire request fails without applying changes. A request can span collections, and each key can appear at most once per request. A successful batch with mutations becomes visible atomically, and Flashlight acknowledges it after durable commit. A batch containing only checks returns an empty revision list and performs no storage write. Each read observes committed state at a point during the request and includes batches completed before the read began.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, JSON, operation, revision, or page token, or a repeated key in a batch |
| `RESOURCE_EXHAUSTED` | A size, operation-count, or page-size limit was exceeded |
| `ALREADY_EXISTS` | A `Put` with `if_absent` targets an existing key |
| `NOT_FOUND` | A `Get`, revision-checked `Put`, `Delete`, or `CheckRevision` targets a missing key |
| `ABORTED` | The expected revision differs from the current revision |
| `FAILED_PRECONDITION` | The requested ready secondary index is unavailable |
| `UNAVAILABLE` | The service is recovering or cannot confirm the outcome of a commit. Mark an unknown commit outcome explicitly when the service can report it. |

A lost response or client deadline can leave the outcome unknown. The caller can use `Get` to reconcile the affected state before deciding whether to submit a new batch. After a revision conflict, read the current state before recomputing an operation.

Applications can enforce uniqueness with a keyed reservation and `Put` with `if_absent` in the same batch as the corresponding document. Applications that manage expiry can use a range query on an indexed expiry field and revision-checked `Delete` for stale documents.

## 3. Go architecture and persistence

Use the Go standard library for application logic and operations. Flashlight uses Tarp, ConnectRPC, the Go Protobuf runtime, and the Prometheus client.

| Component | Responsibility |
| --- | --- |
| Document model and application use cases | Express keys, documents, revisions, and conditional operation semantics in Go. Define the storage interface where the use cases consume it. |
| `internal/connectapi` | Convert between Protobuf and Go types, apply wire message and response budgets, and map application errors to Connect status codes. |
| `internal/httpserver` | Configure TLS and authorize client identities, apply HTTP request admission and deadlines, expose health probes, and drain the HTTP server. |
| `internal/tarpstore` | Initialize the database, encode storage keys, read committed snapshots, and validate and commit batches while holding the mutation lock. Apply online maintenance to the open handle and perform offline recovery. |
| `internal/admin` and `internal/adminapi` | Admit, run, and record authorized Admin jobs. Translate between the job model and Protobuf. |
| `internal/config` | Define the environment schema and read typed settings for each binary. |
| `server/cmd/` | Assemble the serving process and the dedicated recovery tools. Own process signals, resource lifetimes, and output. |

Keep dependency direction toward the application core. The application types and storage interface use Go types independent of generated Protobuf types and Tarp. The command assembles the service with explicit constructor calls. It passes handlers and health callbacks to the HTTP server, and the Connect adapter supplies the response byte budget to the document service. This lets the application and storage layers apply pagination without depending on the wire encoding.

One process owns a Tarp directory. Use a document key prefix and length-prefixed collection component followed by the ID bytes. This gives each collection a contiguous key range and preserves ID order within it. Store the revision and original JSON bytes together. Keep the on-disk encoding version independent of the RPC version.

For `Apply`, serialize condition evaluation and publication under one mutation lock. Read and check the affected keys before building a Tarp `WriteBatch` and calling `Apply` once. Tarp publishes the batch atomically. The Flashlight mutation lock makes the earlier condition checks part of the same operation. Use Tarp's B+tree mode and a short-lived snapshot for each ordered list call.

Treat a Tarp `Committed` outcome as committed even if the storage operation also reports an error. Fence the handle when a commit is unknown or Tarp reports `ErrUnhealthy`. An unknown commit returns `UNAVAILABLE` with `CommitOutcomeUnknown`. Newly started valid RPCs return `UNAVAILABLE` while fenced. Restart the process against the existing directory to recover before resuming service.

See the [Tarp batch implementation](https://github.com/anaregdesign/tarp/blob/483b40e/write_batch.go), [Tarp durability model](https://github.com/anaregdesign/tarp/blob/483b40e/docs/durability.md), and [Connect protocol](https://connectrpc.com/docs/protocol/).

### Storage engine boundary

| Owner | Responsibility |
| --- | --- |
| Flashlight | Own the document model, JSON and revision rules, RPC contracts, and the logical encoding of keys and values. Decide which keys to read, which ranges to scan, and which mutations must commit together. Evaluate document preconditions and translate storage outcomes into RPC results and service recovery behavior. Own maintenance operations and their policy, including when to stop the service and how to resume after restore. |
| Tarp | Own the embedded ordered key-value engine and its physical files, exclusive directory lease, atomic durable batches and their outcomes, committed snapshots, and point and range reads over byte keys. Provide crash recovery, compaction and space reclamation, and backup, verification, and restore primitives. |

For Query and secondary indexes, Flashlight owns field extraction, index definitions, key layout, build and publication, query bounds, and cursors. It groups document and index mutations into one Tarp batch and reads index keys and document values from the same Tarp snapshot. Tarp supplies the atomicity, ordering, and read consistency for those operations.

Backup verification from Tarp describes the stored key-value records. Flashlight owns document-level checks after restore and any document counts it reports. A Tarp live-key count can include index entries and index metadata alongside documents.

When Flashlight needs a missing storage-engine capability or finds a performance limitation attributable to Tarp, open or reuse an [upstream Tarp Issue](https://github.com/anaregdesign/tarp/issues) and link it from the originating Flashlight Issue. Capture the required behavior, the pinned Tarp version, and a reproducer or representative workload where available. For performance, distinguish time spent in Tarp from RPC handling, Flashlight lock wait, key encoding, and excess work caused by Flashlight's access pattern. Include the observed result and the target that the workload needs.

## 4. Deployment and recovery

The server binds to loopback by default. For a deployment with separate application hosts, configure the listener through the [environment](configuration.md) and use [mutual TLS](mutual-tls.md) on a private network restricted to the authorized application hosts. Keep document bodies, document identifiers, and credentials out of logs. Limit operating-system access to the database and backup directories.

Set `FLASHLIGHT_DATA_DIR` to the intended directory and run `flashlight-init` to initialize it. The Server opens an existing database and refuses an absent or empty directory. A terminal storage fence starts a drain and exits with an error for the supervisor to restart the process. See the [operations guide](operations.md) for readiness, request limits, backup verification, and restart procedures.

Use the Admin API to back up the running database. Restore a verified backup into a new directory with the dedicated offline tool and validate it before serving it. After restoration, clients discard pre-restore revisions, page tokens, and unresolved operations. Reconcile application state against the backup cutoff before opening traffic.

## 5. Acceptance criteria

| Area | Scenarios |
| --- | --- |
| Document API | Verify input limits, original JSON preservation, ordered pagination, cross-collection batch atomicity, and one winner among competing revision-checked operations. |
| Secondary indexes | Verify compound query bounds, ordered cursors, atomic document and index updates, online generation builds, and recovery. |
| Durability | Verify recovery after interruption before and after commit, including loss of the response. |
| Maintenance | Verify online backup, offline verification and restore, capacity reclamation, and survival of live documents and revisions through compaction. |

Replication and automatic expiration are outside the single-node scope.
