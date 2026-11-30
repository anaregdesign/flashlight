# Flashlight Database Design

Flashlight is a server-side document database written in Go. Flint is its first client. The initial release runs one database process backed by Tarp. Flint instances connect to it through ConnectRPC using Protocol Buffers. A later release will add leaderless high availability while preserving the document API and its consistency guarantees.

## 1. Document model

One Flashlight instance serves one logical database. The pair `(collection, id)` identifies a document. Both components are case-sensitive ASCII strings made up of letters, digits, periods, underscores, tildes, and hyphens. Clients assign IDs. A successful create implicitly creates the collection if needed.

The document body is a single UTF-8 JSON object. Flashlight validates the object, rejects duplicate member names and trailing JSON values, and preserves the original bytes, including large integer literals. Applications own document schemas and field meanings. Flashlight stores a separate, server-generated `revision` for each version. Revisions are 16 opaque bytes. Clients use them for equality checks. Each creation and replacement gets a fresh revision, including when a deleted key is recreated.

| Limit | Initial value |
| --- | --- |
| Collection name | 1 to 64 bytes |
| Document ID | 1 to 256 bytes |
| JSON body | 256 KiB with a maximum nesting depth of 32 levels |
| Operations per write | 1 to 32 |
| Encoded request or response | 4 MiB |
| List page size | 50 by default, up to 100 |

These limits are initial values. Validate them against Flint's expected document sizes and concurrent load before release.

## 2. RPC contract

Expose a unary `DocumentService` in the `flashlight.v1` Protobuf package. Protobuf defines keys, revisions, operations, and results. Document bodies are `bytes` fields containing JSON. The Go client uses binary Protobuf over Connect.

| RPC | Request | Result |
| --- | --- | --- |
| `Get` | Collection and ID | The document and its revision from a committed state, or `NOT_FOUND` |
| `List` | Collection, optional page size, optional page token | A page of documents in ascending byte order by ID, with a token when more results exist |
| `Write` | An ordered list of conditional operations | One atomic result, with new revisions for creates and replacements in input order |

### Pagination

Each `List` call reads one Tarp snapshot and releases it before responding. An unused collection returns an empty page. A page may contain fewer documents than requested to stay within the response size limit. The next page starts strictly after the last returned ID. Treat page tokens as opaque and bind them to the collection. A sequence of pages can reflect concurrent writes between calls.

### Conditional writes

| Operation | Precondition | Change |
| --- | --- | --- |
| `Create` | The key is absent | Insert the supplied body |
| `Replace` | The key exists and has the expected revision | Replace the entire body and assign a new revision |
| `Delete` | The key exists and has the expected revision | Remove the document |

Every precondition is evaluated against the same committed state. If any precondition fails, the entire request fails without applying changes. A request can span collections, and each key can appear at most once per request. Successful writes become visible atomically, and Flashlight acknowledges them after durable commit. Each read observes committed state at a point during the request and includes writes completed before the read began.

| Result code | Meaning |
| --- | --- |
| `INVALID_ARGUMENT` | Malformed key, JSON, operation, revision, or page token, or a repeated key in a write |
| `RESOURCE_EXHAUSTED` | A size, operation-count, or page-size limit was exceeded |
| `ALREADY_EXISTS` | A create targets an existing key |
| `NOT_FOUND` | A point read, replacement, or deletion targets a missing key |
| `ABORTED` | The expected revision differs from the current revision |
| `UNAVAILABLE` | The service is recovering or cannot confirm the outcome of a commit. Mark an unknown commit outcome explicitly when the service can report it. |

A lost response or client deadline can leave the outcome unknown. The caller reconciles the current state before retrying. For example, a client can read the target document to check whether the intended state transition took place. Flint can restart an authentication flow when it cannot confirm a previous exchange. Recomputing a write after a revision conflict requires reading the new state first.

The initial query surface is key lookup and collection listing. Add field queries, secondary indexes, and automatic expiration when a client has a concrete need for them.

## 3. Flint integration

Flint can evolve its storage layout and workflows around these primitives. The following mappings illustrate the initial integration.

| Workflow | Use of Flashlight |
| --- | --- |
| Resume an authentication flow | Store pending requests, challenges, and sessions in the shared database. Any Flint instance can retrieve the state by key. |
| Consume an authorization code or confirmation or recovery link | Read the record, validate it in Flint, and replace it with a consumed state using its revision. Any durable state produced by the exchange can be written in the same request. Concurrent attempts using the same revision can succeed at most once. If the outcome is unknown, Flint can restart the flow without issuing a second result for a consumed credential. |
| Reserve a verified email address | Derive a reservation key from Flint's email comparison rules. Create the reservation and activate the account in one write. An address change can create the new reservation, replace the account, and delete the old reservation in one write. |
| Revoke sessions and UserInfo tokens | Store an authentication generation on the account and record it when issuing grants. Recovery replaces the account's passkeys and advances the generation in one write. Suspension also advances the generation. On use, Flint reads current account state and validates the grant's generation. Reinstating an account leaves older grants invalid. |

Flint assigns a fresh ID to each short-lived credential and checks its expiry when using it. It can periodically page through the relevant collections and delete expired documents using their observed revisions. A cleanup attempt loses to a concurrent replacement when the revision has changed. Flashlight's data model and write conditions need no clock for this workflow.

Use the [Flint external specification](https://github.com/anaregdesign/flint/blob/575f98e/docs/external-specification.md) and [OAuth 2.0 authorization code requirements](https://www.rfc-editor.org/rfc/rfc6749.html#section-4.1.2) when verifying the integration.

## 4. Go architecture and persistence

Use the Go standard library for application logic and operations. The direct runtime dependencies are Tarp, ConnectRPC, and the Go Protobuf runtime. Pin them when bootstrapping the implementation.

| Component | Responsibility |
| --- | --- |
| Document model and application use cases | Express keys, documents, revisions, and conditional write semantics in Go. Define the storage interface where the use cases consume it. |
| ConnectRPC adapter | Convert between Protobuf and Go types, enforce transport limits, and map application errors to Connect status codes. |
| Tarp adapter | Encode storage keys, read committed snapshots, and validate and commit writes while holding the write lock. |
| `server/cmd/flashlight` | Assemble dependencies, parse configuration, and run the service and offline maintenance commands. |

Keep dependency direction toward the application core. The application types and storage interface use Go types independent of generated Protobuf types and Tarp.

One process owns a Tarp directory. Use a document key prefix and length-prefixed collection component followed by the ID bytes. This gives each collection a contiguous key range and preserves ID order within it. Store the revision and original JSON bytes together. Keep the on-disk encoding version independent of the RPC version.

For writes, serialize condition evaluation and publication under one writer lock. Read and check the affected keys before building a Tarp `WriteBatch` and calling `Apply` once. Tarp publishes the batch atomically. The Flashlight writer lock makes the earlier condition checks part of the same operation. Use Tarp's B+tree mode and a short-lived snapshot for each ordered list call.

Treat a Tarp `Committed` outcome as committed even if the storage operation also reports an error. After an unknown storage commit, stop serving requests on that handle. Reopen and recover the database before resuming service. Report the uncertainty to the caller.

See the [Tarp batch implementation](https://github.com/anaregdesign/tarp/blob/483b40e/write_batch.go), [Tarp durability model](https://github.com/anaregdesign/tarp/blob/483b40e/docs/durability.md), and [Connect protocol](https://connectrpc.com/docs/protocol/).

## 5. Deployment and recovery

The initial service binds to loopback by default and has no database client authentication. For a deployment with separate Flint hosts, use an explicitly configured listener, TLS, and a private network restricted to the authorized application hosts. Keep document bodies, account identifiers, and credentials out of logs. Limit operating-system access to the database and backup directories.

Use Tarp's backup, verification, and restore facilities in offline maintenance commands. Restore a verified backup into a new directory and validate it before using it as the database. After restoration, clients discard pre-restore revisions, page tokens, and unresolved write attempts. They reconcile application state before issuing new writes. Before reopening Flint to authentication traffic, invalidate outstanding flows and grants that could have been rolled back and reconcile account changes and revocations made after the backup.

Flint can continue when one of its own instances stops, provided the single Flashlight node remains reachable. A Flashlight outage requires restarting or restoring that database before dependent operations resume.

## 6. Leaderless high availability

Start with a fixed group of three nodes and replicate the entire logical database to each node's local Tarp store. Any healthy node can coordinate a request. Progress with two reachable members must require no standing leader.

Order conditional writes through consensus. Acknowledge a write once its decision is committed and durable on a majority. Reads must reflect completed writes. During a partition, nodes that cannot confirm the required state return `UNAVAILABLE`. A partial batch must never become visible.

Replicate a versioned logical write request and apply it as one unit. All replicas must derive the same result and revisions from the agreed state and command. Persist the applied position with the batch. Define the protocol for interrupted coordinators, replay, recovery, and replica replacement before deploying HA. Keep the whole database in one replication group initially so cross-collection writes retain their atomicity.

Select the consensus protocol and set availability, latency, and recovery targets in the HA design. Evaluate linearizable reads and conditional writes, durable majority acknowledgment, and progress when coordinators contend.

## 7. Acceptance criteria

| Milestone | Scenarios |
| --- | --- |
| Single-node database | Verify that a failed condition leaves all keys unchanged, concurrent writes using one revision produce a single winner, and acknowledged writes survive process restart. Verify that listing respects page bounds and returns IDs in order. Test interruption before and after durable commit. |
| Flint integration | Run two Flint instances against one Flashlight node. Stop the instance that started an authentication flow and continue from the other. Submit the same valid code or link concurrently and observe at most one success. Attempt concurrent registrations for one verified email and observe one active account. Verify that recovery and suspension invalidate previously issued grants. |
| Leaderless HA | Lose one node, partition the group two-to-one, interrupt a request coordinator, and rejoin a lagging replica. Confirm continued service on the majority, no stale authentication reads from the minority, no duplicate code consumption, and no loss of acknowledged writes. |
