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
| `Apply` | An ordered list of conditional `Put` and `Delete` operations | One atomic result, with new revisions for `Put` operations in input order |

### Pagination

Each `List` call reads one Tarp snapshot and releases it before responding. An unused collection returns an empty page. A page may contain fewer documents than requested to stay within the response size limit. The next page starts strictly after the last returned ID. Treat page tokens as opaque and bind them to the collection. A sequence of pages can reflect operations committed between calls.

### Conditional operations

| Operation | Precondition | Change |
| --- | --- | --- |
| `Put` with `if_absent` | The key is absent | Insert the supplied body and assign a revision |
| `Put` with `expected_revision` | The key exists and has the expected revision | Replace the entire body and assign a new revision |
| `Delete` | The key exists and has the expected revision | Remove the document |

Each `Put` specifies exactly one condition. The Go SDK submits single-operation `Put` and `Delete` methods through `Apply`.

Every precondition is evaluated against the same committed state. If any precondition fails, the entire request fails without applying changes. A request can span collections, and each key can appear at most once per request. A successful batch becomes visible atomically, and Flashlight acknowledges it after durable commit. Each read observes committed state at a point during the request and includes batches completed before the read began.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, JSON, operation, revision, or page token, or a repeated key in a batch |
| `RESOURCE_EXHAUSTED` | A size, operation-count, or page-size limit was exceeded |
| `ALREADY_EXISTS` | A `Put` with `if_absent` targets an existing key |
| `NOT_FOUND` | A `Get`, revision-checked `Put`, or `Delete` targets a missing key |
| `ABORTED` | The expected revision differs from the current revision |
| `UNAVAILABLE` | The service is recovering or cannot confirm the outcome of a commit. Mark an unknown commit outcome explicitly when the service can report it. |

A lost response or client deadline can leave the outcome unknown. The caller can use `Get` to reconcile the affected state before deciding whether to submit a new batch. After a revision conflict, read the current state before recomputing an operation.

Flashlight supports key lookup and collection listing. Applications can enforce uniqueness with a keyed reservation and `Put` with `if_absent` in the same batch as the corresponding document. Applications that manage expiry can traverse a collection with `List` and use revision-checked `Delete` for stale documents.

## 3. Go architecture and persistence

Use the Go standard library for application logic and operations. Flashlight uses Tarp, ConnectRPC, the Go Protobuf runtime, and the Prometheus client.

| Component | Responsibility |
| --- | --- |
| Document model and application use cases | Express keys, documents, revisions, and conditional operation semantics in Go. Define the storage interface where the use cases consume it. |
| ConnectRPC adapter | Convert between Protobuf and Go types, enforce transport limits, and map application errors to Connect status codes. |
| Tarp adapter | Encode storage keys, read committed snapshots, and validate and commit batches while holding the mutation lock. |
| `server/cmd/flashlight` | Assemble dependencies, parse configuration, and run the service and offline maintenance commands. |

Keep dependency direction toward the application core. The application types and storage interface use Go types independent of generated Protobuf types and Tarp. The command assembles the service with explicit constructor injection. Component `provider` subpackages construct instances and pass dependencies. Request processing, storage rules, and lifecycle remain in their owning packages.

One process owns a Tarp directory. Use a document key prefix and length-prefixed collection component followed by the ID bytes. This gives each collection a contiguous key range and preserves ID order within it. Store the revision and original JSON bytes together. Keep the on-disk encoding version independent of the RPC version.

For `Apply`, serialize condition evaluation and publication under one mutation lock. Read and check the affected keys before building a Tarp `WriteBatch` and calling `Apply` once. Tarp publishes the batch atomically. The Flashlight mutation lock makes the earlier condition checks part of the same operation. Use Tarp's B+tree mode and a short-lived snapshot for each ordered list call.

Treat a Tarp `Committed` outcome as committed even if the storage operation also reports an error. Fence the handle when a commit is unknown or Tarp reports `ErrUnhealthy`. An unknown commit returns `UNAVAILABLE` with `CommitOutcomeUnknown`. Newly started valid RPCs return `UNAVAILABLE` while fenced. Restart the process against the existing directory to recover before resuming service.

See the [Tarp batch implementation](https://github.com/anaregdesign/tarp/blob/483b40e/write_batch.go), [Tarp durability model](https://github.com/anaregdesign/tarp/blob/483b40e/docs/durability.md), and [Connect protocol](https://connectrpc.com/docs/protocol/).

## 4. Deployment and recovery

The initial service binds to loopback by default and has no database client authentication. For a deployment with separate application hosts, use an explicitly configured listener, TLS, and a private network restricted to the authorized application hosts. Keep document bodies, document identifiers, and credentials out of logs. Limit operating-system access to the database and backup directories.

Use Tarp's backup, verification, and restore facilities in offline maintenance commands. Restore a verified backup into a new directory and validate it before using it as the database. After restoration, clients discard pre-restore revisions, page tokens, and unresolved operations. Reconcile application state against the backup cutoff before opening traffic.

## 5. Acceptance criteria

| Area | Scenarios |
| --- | --- |
| Document API | Verify input limits, original JSON preservation, ordered pagination, cross-collection batch atomicity, and one winner among competing revision-checked operations. |
| Durability | Verify recovery after interruption before and after commit, including loss of the response. |
| Maintenance | Verify offline backup and restore, capacity reclamation, and survival of live documents and revisions through compaction. |

Replication, field queries, secondary indexes, and automatic expiration are outside the single-node scope.
