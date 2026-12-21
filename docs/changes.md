# Document changes and asynchronous indexes

[Flashlight #87](https://github.com/anaregdesign/flashlight/issues/87) adds an optional feed for selected collections. Use it to wake an external consumer, move secondary index maintenance off the primary write path, or both. Leave `FLASHLIGHT_CHANGES` unset and omit `async` and `count` for ordinary synchronous indexes. Keep synchronous indexes when a successful write must be immediately visible to a subsequent Query.

The Go examples use `client := connection.Database("flashlight")`. Use the same database handle for WatchChanges and AckChanges. Each database has its own manifest and optional feed. The endpoint shares mTLS identities and Group bindings across databases.

## Provision the feed

Choose the Topic, partition count, retention limits and bootstrap Groups **before** bootstrapping Hitch. Use [flashlight-manage](managed.md) to add external Groups and assign workers. Reserve the Topic for Flashlight publications from this Keyspace. Do not enable raw CDC or add other publishers. A Group receives notices for every enrolled collection unless scoped to a single collection by a publication selector. A Group shares one durable position per partition across its consumers. Use separate Groups for independent applications.

The [live check](../scripts/check-hitch.sh) runs two Flashlight Servers and a filtered reader against three Hitch v0.19.0 Stores with the protected policy below. It verifies redelivery and ACK across Servers, stale reads before worker startup, convergence after updates and deletes, rebuild after a worker stop, and reclamation after both Groups acknowledge the backlog. Set the same environment on every Store. The example uses coordinator ID `flashlight-fixture`. In Gateway mode the certificate `hitch://client/flashlight-fixture` maps to that same coordinator. [Configure Keyspace grants](hitch.md#authorize-the-route) before replacing the IDs with your own.

```sh
export HITCH_STORE_MESSAGING='[{"keyspace":"flashlight","id":"changes","partitions":1,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"],"external":["flashlight-fixture"]},"retention_bytes":1048576,"retain_until_ack":true}]'
```

- **Timed replay** can lose unacknowledged history when either time or byte retention runs out. For a replay reader alongside projections, replace `"retain_until_ack":true` with `"retention_millis":3600000,"protected_groups":["flashlight-projections"]`. This changes the external Group to bounded replay. Protect every additional reader that needs complete history. One hour is then an upper bound. A busy partition can use 1 MiB much sooner. A new Group that does not request offset zero begins at the oldest retained event, even if earlier events have already expired.
- **For retention until ACK**, provision a [protected Topic on Hitch v0.19.0](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/design/messaging.md#protected-delivery) as shown above. Keep `retention_bytes`. Every configured Group starts at zero, including one that has never connected. Only the prefix acknowledged by **all** Groups can be reclaimed. A full partition delays relay. A growing backlog can then exhaust the source shard's bounded Outbox and cause new writes with publications to fail. Provision only Groups that will actually run. Size each partition for peak encoded arrival rate and the longest expected ACK delay, including reassignment. Test a stopped consumer and recovery before relying on this policy.

The Store policy is static. Do not change it in place or during restore. Keep the same Keyspace, Topic and partition count in the Flashlight manifest. Store permissions use Hitch coordinator IDs. Client access uses separate [Flashlight mTLS identities](mutual-tls.md).

## Initialize and run

With the [Hitch connection variables](configuration.md#hitch-connection) set, run the initializer once on an empty Keyspace. The feed and index catalog are immutable. The example adds one asynchronous index and a materialized count per status.

```sh
export FLASHLIGHT_HITCH_KEYSPACE=flashlight
export FLASHLIGHT_DATABASES='["flashlight"]'
FLASHLIGHT_CHANGES='{"topic":"changes","partitions":1,"collections":["tickets"]}' \
FLASHLIGHT_INDEXES='[{"collection":"tickets","name":"by_status","fields":[{"path":["status"],"type":"string"}],"async":true,"count":true}]' \
flashlight-init
```

For fixed assignments start one supervised worker per zero-based partition with the same Hitch connection settings. Its reserved Group is `flashlight-projections`. Give each process a unique consumer name. The worker reads the manifest through the selected route. For an external-only feed omit the asynchronous definitions, projection Group and workers.

```sh
FLASHLIGHT_PROJECTION_PARTITION=0 FLASHLIGHT_PROJECTION_CONSUMER=tickets-worker-0 flashlight-project
```

For timed replay, establish subscriptions **before accepting writes**. Only external consumers can use timed replay. The reserved projection Group requires protected, unfiltered history with no automatic quarantine. For automatic assignment follow [the managed worker guide](managed.md). Server readiness does not check worker progress, publisher permissions or retention. Monitor workers independently and check Query and Count against known writes.

In a separate process, set the [listener and mTLS settings](configuration.md#listener-and-tls) and bind an authorized Document client URI to the external Group. Keep assignments and the outbound Hitch principal consistent across replicas so another Server can resume a delivery. A mapped caller is also a Document API client with read and write access.

```sh
export FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS='["spiffe://example.internal/services/auth"]'
export FLASHLIGHT_TLS_CHANGE_GROUPS='[{"uri":"spiffe://example.internal/services/auth","group":"external"}]'
flashlight
```

There is no Group selector in the request. An unassigned caller cannot watch or acknowledge changes. If only projections need the feed, omit the external Group and the URI binding.

## Consume changes

A successful Apply on an enrolled collection commits a publication obligation for each Put (including a patch) and each deletion of a live document in the same Hitch decision as the primary mutation. Checks, missing-key deletes, failed batches and worker updates produce no notices. Relay is asynchronous. An empty frame does not prove that all committed changes have arrived.

Each notice carries a key, update time, deletion flag, offset and opaque event ID. A deletion carries the last live update time, which can match the preceding Put. Use `EventID` to deduplicate. A subsequent Get may see a newer version or a missing document. There is no historical body in the event.

Watch each partition separately. Hitch maps the encoded primary key by the first four SHA-256 bytes interpreted as a big-endian integer modulo the partition count. Events for one key stay in order. Different keys can interleave across transactions. Events from one Apply can arrive in different deliveries or partitions.

### Handle individual changes

[Flashlight #90](https://github.com/anaregdesign/flashlight/issues/90) uses a server stream for `WatchChanges` and a separate unary `AckChanges`. The [Go SDK](../sdks/go/changes.go) can handle the ACK for you. Run one watch per partition with a unique consumer name per worker. This example uses partition zero.

```go
func consume(ctx context.Context, client *sdk.Database, requireOrigin bool,
	handle func(context.Context, sdk.Change) error) error {
	return client.Watch(ctx, sdk.Subscription{
		Partition: 0, Consumer: "tickets-audit-0", RequireOrigin: requireOrigin,
	}, handle)
}
```

Return success only after recording the effect durably with its event ID or completing an idempotent operation. `Watch` skips empty frames, calls the handler sequentially and acknowledges a delivery only after every handler succeeds. A handler failure, cancellation before ACK, retention gap or terminal RPC error stops the loop. Earlier successes in a failed delivery can repeat. `Watch` gives each unary ACK 20 seconds or the caller’s earlier deadline. An ACK error or timeout stops the loop, even when the same status would be retryable on a streaming connection. A timeout can leave the outcome uncertain. Resume from the durable Group position.

### Handle complete deliveries

Use `client.WatchChanges` for explicit control. It validates local arguments and returns a `*sdk.ChangeStream`. The first `Receive` opens the RPC. Read from one goroutine and call `Close` to interrupt a blocked receive or reconnect. The following example accepts a function that durably processes a batch. It uses `context`, `fmt`, `time` and the Flashlight `sdk`. With manual ACKs, set your own deadline.

```go
func consumeBatches(ctx context.Context, client *sdk.Database, sub sdk.Subscription,
	process func(context.Context, []sdk.Change) error) error {
	stream, err := client.WatchChanges(ctx, sub)
	if err != nil {
		return err
	}
	defer stream.Close()
	for {
		d, err := stream.Receive()
		if err != nil {
			return err
		}
		if len(d.Changes) == 0 {
			continue
		}
		if err := process(ctx, d.Changes); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		ackCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		next, err := client.AckChanges(ackCtx, sub, d.AckToken)
		cancel()
		if err != nil {
			return err
		}
		if want := d.NextOffset + uint64(len(d.Changes)); next < want {
			return fmt.Errorf("ACK returned offset %d, expected at least %d", next, want)
		}
	}
}
```

A delivery uses up to 32 events and 128 KiB of event credit. The projection worker has a separate 256 KiB limit. The Server checks the sum of encoded Hitch event sizes against `OutstandingBytes` before forwarding or processing any event. The Go SDK checks every document key in a delivery before returning it or calling the first handler. An invalid document key or inconsistent event credit stops delivery without an ACK. See the [delivery contract](storage-contracts.md#delivery).

`NextOffset` is the first unacknowledged offset, `OldestOffset` is the first retained offset and `EndOffset` is the exclusive partition end. The first frame can already contain data. When idle, the stream returns empty readiness and heartbeat frames without an ACK token. Heartbeats normally arrive at half the 30-second assignment lease. Keep receiving. Empty frames require no delay or ACK.

### Reconnect and resume

- Set `RequireOrigin` only when creating a Group that must start at offset zero. Once the SDK receives a valid frame, including an empty one, it clears this requirement for reconnects. When opening a new watch for an established Group, pass `false`.
- A transient disconnect, `UNAVAILABLE` response or premature end of stream triggers reconnect with randomized exponential backoff capped at 2 seconds while the context is live. A receive that sees no frame for 40 seconds also triggers reconnect. This timer runs while waiting for a frame. Cancel the context to stop. Allow [separate HTTP capacity](configuration.md#http-limits-and-deadlines) for ACKs.
- Only a committed ACK advances past delivered events. A selector skips excluded offsets between deliveries. A duplicate ACK can report the cursor after such a skip. A successful send, a completed handler and a closed stream leave the cursor alone. A lost ACK reply can mean the Group already advanced. Hitch can retry the same token within its operation deadline. A consumer can repeat the most recent ACK within the same assignment.
- Finish processing and ACK within 30 seconds of the Store issuing the range, including network time. One range can be outstanding. Reconnecting to its current assignment replays that exact range without extending the deadline. An expired or reassigned lease invalidates the old token. The next assignment starts at the durable cursor and can group unread events differently.
- A caller without a Group binding gets `PERMISSION_DENIED`. An unconfigured feed or rejected Hitch principal or Group policy produces `FAILED_PRECONDITION`. Fix the configuration before opening another watch.
- An assignment conflict (`ABORTED`) ends the watch. Ensure the previous owner has stopped and wait for its lease to expire before taking over. Reopen with the same Group binding. Switching the consumer name does not reset progress. An ACK after replay expiry may fail with `OUT_OF_RANGE` (`sdk.ErrOffsetExpired`). For a retention gap, follow [gap recovery](#recover-after-a-gap).

The projection worker uses the Hitch SDK stream directly. It closes a failed subscription before reopening on transient storage errors, remote exhaustion or conflicts. The [retry window](projection-operations.md) doubles from 1 to 10 seconds, with randomized waits in the upper half of the window. A rejected Group policy, permission failure, malformed delivery, expired cursor, history change, oversized single key or unknown commit outcome stops the worker. Resolve the cause and resume with fresh primary reads. See [worker invariants](projection-engine.md#external-streaming-delivery).

## Query and Count

Use `AllowEventual: true` (Connect JSON `allowEventual`) on every asynchronous Query. Otherwise the Server returns `FAILED_PRECONDITION`. Count explicitly requests an eventually consistent counter for one complete typed tuple, in declared order, on an index with `count: true`. It has no range, page or field mask. An absent counter means zero. For the example above, use the [same imports as the service client](service-client-release.md#query-and-apply-update-time-checks).

```go
func openTickets(ctx context.Context, client *sdk.Database) (sdk.Page, uint64, error) {
	tuple := []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "open"}}}
	page, err := client.Query(ctx, sdk.Query{
		Collection: "tickets", Index: "by_status", EqualPrefix: tuple, AllowEventual: true,
	})
	if err != nil {
		return sdk.Page{}, 0, err
	}
	count, err := client.Count(ctx, "tickets", "by_status", tuple)
	return page, count, err
}
```

The worker [pipelines up to four ranges](projection-pipeline.md), re-reads each distinct projected primary and shadow, and combines counter deltas per tuple. Each guarded transaction replaces a batch of projected images, covering rows and affected counters together. Updates to documents in one source batch can become visible separately. Query and Count are separate reads and can observe different progress. Count includes all matching projected documents, even if Query returns a short page. Keep write preconditions on primary documents. See the [projection invariants and verification](projection-engine.md).

## Recover after a gap

If the required position precedes the retention floor, `WatchChanges` returns a final `offset_expired` frame with no events or token. In Go check `errors.Is(err, sdk.ErrOffsetExpired)`. With `ChangeStream.Receive`, compare the accompanying delivery's `NextOffset` and `OldestOffset` to identify the missing interval. The projection worker stops on this error. For external effects, recover missing history from an independent archive. Current documents cannot reconstruct intermediate writes or prior side effects.

To catch up a late first start or a stopped worker, quiesce source writes, pause workers and run the following command with the Hitch connection settings. Also use it to check current projected state after a suspected gap.

```sh
flashlight-rebuild
```

The command scans each asynchronously indexed collection in pages of up to eight primary records, including persistent deletion markers. It reconciles current primaries against the last projected images using the worker's guarded updates. Verify representative tuples, covering bodies and counts before resuming. For [checkpointing and resume](rebuild.md), keep the same source and pause writers and workers across interruptions. A sweep has no shared snapshot. After intervening writes start a fresh sweep. Rebuild assumes an internally consistent projection and retained markers. It cannot repair arbitrary corruption, recreate event history, replay external effects or advance a Group cursor.

**An expired durable cursor remains expired after rebuild.** Flashlight has no skip or reset API. For an external consumer, reconcile missing effects and provision a fresh subscription with the required policy. The projection Group name is fixed. If that Group is expired, plan a [controlled transfer](admin.md#replace-an-older-format) to a fresh Keyspace and Topic with fresh Group state and worker streams established before transfer. Account for publications caused by the copy. After a [restore](operations.md#restore-drill-and-cutover), discard old tokens and reconcile external effects with the restored cut before resuming consumers.
