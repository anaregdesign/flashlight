# Projection pipeline and managed assignments

[Issue #93](https://github.com/anaregdesign/flashlight/issues/93) changes
the worker's transaction and ACK boundaries.
[Issue #94](https://github.com/anaregdesign/flashlight/issues/94) lets
one worker own multiple partitions and lets membership change while those
transactions execute. The [projection invariants](projection-engine.md)
still hold per committed transaction. An external Watch has a separate
single-range contract.

## Rejected designs

| Attempt | Counterexample | Decision |
| --- | --- | --- |
| Apply an increment per notification | Two events for a single new member add two. A lost ACK can repeat the same error. | Read the latest primary and old shadow once per distinct key per attempt. |
| Check only the net count delta | One departure and one arrival cancel. An observed zero count cannot account for the departure even though the final value fits. | Record both totals, guard the counter, subtract departures before adding arrivals. |
| Use the durable cursor as each frame's first offset | A range of length three starts at 10. Its successor starts at 13 while the cursor is still 10. | Read the first event's offset, track the exact prefix and ACK its complete token vector. |
| Advance to the greatest completed offset | Work for 10 and 12 succeeded but 11 failed. A cursor of 13 would lose the retry of 11. | Join all work in the selected prefix. Leave the entire prefix unacknowledged on failure. |
| Reuse a token when an owner returns | A partition moves from A to B to A with no ACK. Owner name and offset match the old values. | Bind the subscription to incarnation and generation. Hitch also checks the current lease epoch and token. |
| Make external consumers share a single retention guarantee | A stopped optional reader can retain every event and ultimately prevent new publications. | Protect required readers. Let bounded replay readers expire and surface the gap. |

## Transaction and retry boundary

For a batch of distinct keys, take the union of all moved, counted tuples.
Compute removals and additions separately for each such tuple. Read its
counter once. A guarded Apply validates the primary and shadow of every
key, including absences, and the affected counters. No counter mutation
is necessary when removals and additions cancel. The guard and arithmetic
check still apply. On an arithmetic anomaly validate the observations in a
check-only request before reporting corruption. A successful validation
of an arithmetic anomaly still fails the worker operation.

Read at most 15 full image keys per page. This allows 262,528 bytes per
primary or shadow plus a 1,024-byte framing allowance under a 4 MiB
target. Give the full set of affected counter keys to Hitch
`BatchGetKeys`, which partitions requests by Shard and request size.
Validate the concrete Apply against Hitch byte and entry limits. On
a local budget rejection halve a multi-document plan **before**
dispatch along document boundaries. Read each resulting batch afresh.
Fail if a single document cannot fit.
Keep all effects of one document together. Never divide a client's atomic
Apply. Each reconciliation batch can make three immediate guarded
attempts. After a retryable failure the Step releases its charges and
reschedules with jitter in the upper half of a one-second window.
Double the window to a maximum of ten seconds and reset after a successful
ACK. A new attempt always reopens from durable progress. An ambiguous
Apply terminates the pool without an ACK or a new attempt.

Different batches may observe different cuts, commit in any order and
share counter keys. A conflict can force retries, especially for a small
number of popular tuples. The guards supply the serialization point for
each successful change. The worker makes no simultaneous visibility
guarantee for the entire wave. On redelivery it reads current state,
including effects left behind by partial completion or a lost reply.
The notification carries no historical body to reinstall.

## Delivery and bounds

The unit of progress is one (Keyspace, Topic, partition, Group). Inspect
the live policy and pin the subscription to its incarnation and generation.
The projection Group must be protected, unfiltered and free of quarantine
or automatic dead-letter advancement. The [Camp worker pool](https://github.com/anaregdesign/camp/tree/v0.4.0/workerpool)
rotates opportunities among Namespaces and partitions. A worker process
shares one [governor](governor.md) and one Hitch client. A registration
holds metadata only. The standalone pool defaults to eight workers, four
streams, four controls, 1,024 queue entries, 65,536 registrations and
256 MiB of reservations. Hosted tasks use the host's common limits.

Managed mode reserves a [single Receiver](projection-scale.md) and
2 MiB for eight 256 KiB ranges. Four ordinary tasks reconcile distinct
positions under Camp worker and control reservations. The assignment
watch, subscription membership and CAS vector have separate metadata
costs. Keep Store limits large enough for both watch and delivery members.
The combined host must budget this Receiver in addition to other products.

Static execution uses the following bounded rotation.

1. A Step reserves one stream, one control and the governor estimate
   of `(4 + batch keys) MiB` plus 256 KiB. Inspect ownership. The receive
   timeout is 500 ms. An idle read holds no worker slot. Another target can
   run after each Step. Consecutive empty reads back off by 100, 200, 400
   and then 500 ms; receiving data resets the delay. Neither deadline scans
   documents.
2. Receive at most one nonempty range, bounded by 256 KiB and four times
   the configured batch size, at most 64 events. A heartbeat grants no
   work. Reject gaps, invalid credit and malformed events. Close the stream.
3. Borrow one worker through `WithWorker` without dropping the existing
   charges. If admission is paced, return from the Step and retain the wave;
   do not hold a Worker while waiting or retain the Control needed by a
   feedback refresh. Recheck assignment and admission before resuming.
   Retain the remaining batches across admission waits, including after
   subdivision, and never ACK a partially completed wave.
   Reconcile each distinct projected key in serial batches
   of at most 16. Recheck ownership. Call `AckCompleted` only after
   successful completion of the entire contiguous range. Require the
   returned cursor to equal its exclusive end. A cancelled or failed
   Step leaves incomplete work for redelivery. Each Step uses a 30 s
   deadline. Cancellation joins work before releasing resources.
4. SDK reconnects may replay unfinished work. The next Step uses Hitch's
   durable cursor. Late guarded updates from a former owner may still
   execute, but cannot authenticate a stale ACK.

The pool bounds reservations. Measure RSS separately for transport
buffers, allocator overhead, registration metadata and other activity.
The model's general four-range ceiling includes this single-range policy.

## Assignment and retention

Inspect each partition under one cluster incarnation. Obtain a complete
roster before changing assignments. A new revision strictly above the
maximum observed roster revision is valid only while the expected
partition control revisions match. Reject revision exhaustion. An
unchanged winner retains its lease. A changed winner, including a parked
partition, discards issued ranges while keeping durable progress. A
partial Rebalance can leave different partitions on different rosters.
After failure read the vector again and reconcile, including a partition
whose last reply may have been lost. A parked protected reader keeps its
retention pin. An operator must maintain membership for managed groups.

A collection selector matches the encoded primary prefix including its
length byte, and requires an explicit publication. Apply it to external
Groups only. With no outstanding ranges, Hitch may discard only a
leading run of nonmatches for that reader. A later matched range can
therefore start beyond the prior range's end. A duplicate ACK after a
lost reply can also return this newer cursor. For example, after
confirming event 3 the stream may skip nonmatching event 4 before the
retry. The repeated ACK then reports 5, with event 5 still pending.
The selector grants no
authorization. A replay floor may advance past a reader even if physical
history remains for another Group. Surface expiry and require explicit
reconciliation. A protected Group pins its unacknowledged suffix subject
to capacity and explicit operator actions. The pin can backpressure
Relay and eventually writers.

## Verification

Run `lake build` in `formal/`. CI includes
[Pipeline.lean](../formal/Pipeline.lean) with warnings as errors.
The theorems in `Flashlight.Projection.Pipeline` quantify over arbitrary
finite key sets, traces and assignments.

| Lean results | Implementation obligation |
| --- | --- |
| `aggregate`, `delta`, `arithmetic_safe`, `guarded_batch` | [Reconciliation](../sdks/go/direct/hitchstore/projection.go) yields exactly the covering rows and counts of a full derivation from updated shadows. The arithmetic result fits for a representable population. |
| `page_bound`, `subdivision_terminates` | The chosen page size respects the assumed per-record budget. Halving a rejected plan with at least two keys strictly decreases both subproblem sizes. |
| `replay`, `disjoint_commute`, `joined_chunks`, `converged` | Replacing the same images twice is idempotent. Disjoint replacements commute at fixed observed images. A successful join covers every relevant occurrence through its key. After quiescence any finite sequence of batches visiting every changed key restores the final image. |
| `safe_trace`, `wave_bound`, `only_durable_prefix`, `ambiguous_blocks_completion` | [The worker](../sdks/go/direct/hitchstore/worker.go) respects the window and chunk bounds. Durable progress never passes confirmed handling. Each advance consumes an exact prefix with committed results. |
| `delayed_duplicate`, `old_token_fenced`, `can_finish` | A passed prefix or changed fence invalidates a ticket. A current prefix can complete with successful processing and ACK before takeover. |
| `new_roster`, `stale_inspect`, `assignment_trace`, `winning_twice`, `return_after_takeover` | [Controller](../sdks/go/direct/management/controller.go) decisions preserve progress independently, including partial updates. A returning worker cannot revive an old ticket. |
| `prefix_exact`, `no_filter_loss`, `retry_after_filter`, `protected_retained`, `replay_can_expire` | A collection prefix selects exactly that collection under the valid encoding. Skipping nonmatches preserves selected order. The trim limit respects all protected pins. Replay has a different guarantee. |

The model assumes the [Hitch messaging contract](https://github.com/anaregdesign/hitch/blob/v0.23.1/docs/design/messaging.md)
and [subscription contract](https://github.com/anaregdesign/hitch/blob/v0.23.1/docs/design/subscriptions.md).
An issued range is a consecutive segment of one immutable partition log.
A ticket represents an exact authenticated token vector under the active
fence. Scope, credit accounting and replay identity are supplied by Hitch.
A split, merge or leader change reloads committed rows and progress, or
revokes a lease. These are stuttering and takeover transitions respectively.
An older backup starts a separate trace in a new incarnation. Restore does
not promise monotonic progress from the interrupted cluster.

The proof assumes revision soundness, guarded atomic Apply, valid encodings,
an initially coherent projection and exclusive ownership of derived keys.
It abstracts the parallel implementation by its serialized committed
decisions and a join over the keys actually processed. The ledger is ghost
state recording completed work, with no persistent worker storage. The
proof does not establish Go implementation equivalence, transport timing,
quorum behavior, membership discovery accuracy or eventual scheduling.
Convergence requires delivery of every final relevant change, stable
ownership, successful retries and enough processing capacity. A zero
subscription lag cannot exclude outstanding source Outbox work.
