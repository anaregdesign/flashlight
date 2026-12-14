# Document changes and asynchronous indexes

[Flashlight #87](https://github.com/anaregdesign/flashlight/issues/87) adds an optional feed for selected collections. Use it to wake an external consumer, move secondary index maintenance off the primary write path, or both. Leave `FLASHLIGHT_CHANGES` unset and omit `async` and `count` for ordinary synchronous indexes. Keep synchronous indexes when a successful write must be immediately visible to a subsequent Query.

## Provision the feed

Choose the retention policy, Topic, partition count and Groups **before** bootstrapping Hitch. Reserve the Topic for Flashlight publications from this Keyspace. Do not enable raw CDC or add other publishers. Every authorized Group receives notices for every enrolled collection. A Group shares one durable position per partition across its consumers. Use separate Groups for independent applications.

The [live check](../scripts/check-hitch.sh) runs two Flashlight Servers against three Hitch v0.10.0 Stores with the protected policy below. It verifies redelivery and ACK across Servers, stale reads before worker startup, convergence after updates and deletes, rebuild after a worker stop, and reclamation after both Groups acknowledge the backlog. Set the same environment on every Store. The example uses the outbound coordinator identity `hitch://coordinator/flashlight-fixture`. Replace the coordinator IDs with your own.

```sh
export HITCH_STORE_MESSAGING='[{"keyspace":"flashlight","id":"changes","partitions":1,"publishers":["flashlight-fixture"],"groups":{"flashlight-projections":["flashlight-fixture"],"external":["flashlight-fixture"]},"retention_bytes":1048576,"retain_until_ack":true}]'
```

- **Timed replay**, verified separately on [Hitch v0.9.0](https://github.com/anaregdesign/flashlight/pull/88), can lose unacknowledged history when either time or byte retention runs out. To use it, replace `"retain_until_ack":true` with `"retention_millis":3600000`. One hour is then an upper bound. A busy partition can use 1 MiB much sooner. A new Group that does not request offset zero begins at the oldest retained event, even if earlier events have already expired.
- **For retention until ACK**, provision a [protected Topic on Hitch v0.10.0](https://github.com/anaregdesign/hitch/blob/v0.10.0/docs/design/messaging.md#protected-delivery) as shown above. Keep `retention_bytes`. Every configured Group starts at zero, including one that has never polled. Only the prefix acknowledged by **all** Groups can be reclaimed. A full partition delays relay. A growing backlog can then exhaust the source shard's bounded Outbox and cause new writes with publications to fail. Provision only Groups that will actually run. Size each partition for peak encoded arrival rate and the longest expected ACK delay, including reassignment. Test a stopped consumer and recovery before relying on this policy.

The Store policy is static. Do not change it in place or during restore. Keep the same Keyspace, Topic and partition count in the Flashlight manifest. Store permissions use Hitch coordinator IDs. Client access uses separate [Flashlight mTLS identities](mutual-tls.md).

## Initialize and run

With the [Hitch connection variables](configuration.md#hitch-connection) set, run the initializer once on an empty Keyspace. The feed and index catalog are immutable. The example adds one asynchronous index and a materialized count per status.

```sh
export FLASHLIGHT_HITCH_KEYSPACE=flashlight
FLASHLIGHT_CHANGES='{"topic":"changes","partitions":1,"collections":["tickets"]}' \
FLASHLIGHT_INDEXES='[{"collection":"tickets","name":"by_status","fields":[{"path":["status"],"type":"string"}],"async":true,"count":true}]' \
flashlight-init
```

Start one supervised worker per zero-based partition with the same Hitch connection settings. Its reserved Group is `flashlight-projections`. Give each process a unique consumer name. The worker reads the manifest and connects directly to Hitch. For an external-only feed omit the asynchronous definitions, projection Group and workers.

```sh
FLASHLIGHT_PROJECTION_PARTITION=0 FLASHLIGHT_PROJECTION_CONSUMER=tickets-worker-0 flashlight-project
```

For timed replay, start polling **before accepting writes**. The worker resumes with no explicit start offset. Its first poll can succeed after missing old notices. Server readiness does not check worker progress, publisher permissions or retention. Monitor workers independently and check Query and Count against known writes.

In a separate process, set the [listener and mTLS settings](configuration.md#listener-and-tls) and bind an authorized Document client URI to the external Group. Keep assignments and the outbound coordinator identity consistent across replicas so another Server can resume a delivery. A mapped caller is also a Document API client with read and write access.

```sh
export FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS='["spiffe://example.internal/services/auth"]'
export FLASHLIGHT_TLS_CHANGE_GROUPS='[{"uri":"spiffe://example.internal/services/auth","group":"external"}]'
flashlight
```

There is no Group selector in the request. An unassigned caller cannot pull or acknowledge changes. If only projections need the feed, omit the external Group and the URI binding.

## Consume changes

A successful Apply on an enrolled collection commits a publication obligation for each Put (including a patch) and each deletion of a live document in the same Hitch decision as the primary mutation. Checks, missing-key deletes, failed batches and worker updates produce no notices. Relay is asynchronous. An empty poll does not prove that all committed changes have arrived.

Each notice carries a key, update time, deletion flag, offset and opaque event ID. A deletion carries the last live update time, which can match the preceding Put. Use `EventID` to deduplicate. A subsequent Get may see a newer version or a missing document. There is no historical body in the event.

Poll every partition. Hitch maps the encoded primary key by the first four SHA-256 bytes interpreted as a big-endian integer modulo the partition count. One key keeps its order. Different keys can interleave across transactions. Events from one Apply can arrive in different deliveries or partitions.

The [Go SDK](../sdk/changes.go) provides a polling loop. This example watches partition zero. Run a loop for each partition with a unique consumer per worker. Set `requireOrigin` only on initial Group creation when missing history must fail. On resume pass `false`.

```go
func consume(ctx context.Context, client *sdk.Client, requireOrigin bool,
	handle func(context.Context, sdk.Change) error) error {
	return client.Watch(ctx, sdk.Subscription{
		Partition: 0, Consumer: "tickets-audit-0", RequireOrigin: requireOrigin,
	}, handle)
}
```

Return success from the handler only after durably recording the effect with the event ID or completing an idempotent operation. Watch handles changes sequentially and acknowledges the entire delivery only after all handlers succeed. Cancellation, handler failure, a gap or an RPC error ends the loop. A lost reply or failed handler can cause redelivery, including events already processed.

Under a transient partition conflict or route change, the Server can repeat an identical pull or ACK up to twice within the request deadline. It preserves the consumer and token. A fenced consumer must reacquire its assignment. The SDK reports any remaining RPC failure to the caller.

For manual control, use `client.PullChanges(ctx, sub)` and `client.AckChanges(ctx, sub, delivery.AckToken)`.

1. A pull offers up to 32 events and 128 KiB of encoded event credit. `NextOffset` is the first unacknowledged offset, `OldestOffset` the first retained offset and `EndOffset` the exclusive partition end. Clear `RequireOrigin` after the initial successful pull, even if it is empty.
2. Back off on empty results. For a nonempty result, process the contiguous delivery durably before sending its opaque token with the same consumer and partition. ACK advances the exclusive position to `delivery.NextOffset + uint64(len(delivery.Changes))`. Never acknowledge partial work.
3. A poll by the current consumer renews its 30-second assignment. The most recent ACK is retryable within the current assignment. After expiry, reassignment or restore, poll again for a valid token. A different consumer name does not reset a Group.

## Query and Count

Use `AllowEventual: true` (Connect JSON `allowEventual`) on every asynchronous Query. Otherwise the Server returns `FAILED_PRECONDITION`. Count explicitly requests an eventually consistent counter for one complete typed tuple, in declared order, on an index with `count: true`. It has no range, page or field mask. An absent counter means zero. For the example above, use the [same imports as the service client](service-client-release.md#query-and-apply-update-time-checks).

```go
func openTickets(ctx context.Context, client *sdk.Client) (sdk.Page, uint64, error) {
	tuple := []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "open"}}}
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

Each worker re-reads the latest primary for each distinct key in the delivery. A guarded transaction per document replaces its projected image, covering rows and affected counters together. Updates to documents in one source batch can become visible separately. Query and Count are separate reads and can observe different progress. Count includes all matching projected documents, even if Query returns a short page. Keep write preconditions on primary documents. See the [projection invariants and verification](projection-engine.md).

## Recover after a gap

For an established Group that falls behind the retention floor, PullChanges returns `offset_expired` with no events or token. In Go check `errors.Is(err, sdk.ErrOffsetExpired)` and compare the returned `NextOffset` and `OldestOffset`. The projection worker stops on this error. For external effects, recover missing history from an independent archive. Current documents cannot reconstruct intermediate writes or prior side effects.

To catch up a late first start or a stopped worker, quiesce source writes, pause workers and run the following command with the Hitch connection settings. Also use it to check current projected state after a suspected gap.

```sh
flashlight-rebuild
```

The command scans each asynchronously indexed collection in pages of up to eight primary records, including persistent deletion markers. It reconciles current primaries against the last projected images using the worker's guarded updates. Verify representative tuples, covering bodies and counts before resuming. A sweep during active writes has no shared snapshot. Repeat after quiescence if convergence is required. It assumes an internally consistent projection and retained markers. It cannot repair arbitrary corruption, recreate event history, replay external effects or advance a Group cursor.

**An expired durable cursor remains expired after rebuild.** Flashlight has no skip or reset API. For an external consumer, reconcile missing effects and provision a fresh subscription with the required policy. The projection Group name is fixed. If that Group is expired, plan a [controlled transfer](admin.md#replace-an-older-format) to a fresh Keyspace and Topic with fresh Group state and workers polling before transfer. Account for publications caused by the copy. After a [restore](operations.md#restore-drill-and-cutover), discard old tokens and reconcile external effects with the restored cut before resuming consumers.
