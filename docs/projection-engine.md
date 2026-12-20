# Asynchronous projections

[Issue #87](https://github.com/anaregdesign/flashlight/issues/87) defines
the projection invariants. The [managed pipeline](projection-pipeline.md)
applies them across parallel batches and changing worker assignments.
An index is synchronous unless its definition sets `async`. A materialized
`count` requires an asynchronous index. Readers of asynchronous Query rows
opt into eventual results. Count is an explicit read of projected state.
Neither operation establishes that all source writes have been projected.

## State and transitions

For each enrolled document key `d`, let `P[d]` be the current primary image.
A deletion marker and a missing key both have no live image. A marker is a
real record with a guarded revision. A missing key has an absence guard.
Let `S[d]` be the last projected live image, or empty. The shadow key is
the primary key with its first byte replaced by `04` (hex). The projection
workers exclusively own shadow, asynchronous covering and count records.

For each asynchronous index `i`, `T(i, x)` is its complete, canonically
encoded typed tuple for eligible image `x` and empty otherwise. Missing
fields, wrong types and non-live images have no tuple. Existing scalar
validation and size limits apply. For every complete tuple `t` maintain

- A covering row `(i,t,d)` exists exactly when `T(i,S[d]) = t`. It holds
  the entire encoded image `S[d]`.
- When enabled, `C[i,t] = |{d : T(i,S[d]) = t}|`. Its key uses the
  covering key's collection, index and complete tuple with prefix `05`
  and no document ID. Absence encodes zero. A stored count is exactly
  eight bytes, a positive unsigned big-endian integer.

An event supplies only the key. Reconciliation observes the primary and
shadow, then the affected counters. A batch read can mix different cuts.
Compute `old = T(i,S[d])` and `next = T(i,P[d])` for every asynchronous
index in the collection. Delete any departed covering row, write the
current image for each new or retained tuple, and replace the shadow.
Remove the shadow for a non-live primary. An unchanged image needs no
mutations. For each enabled count, the change at tuple `t` is

```text
delta(i,t) = [next = t] - [old = t]
```

Aggregate departures and arrivals separately over distinct keys in a
batch. Guard all counters with either kind of change, including a net
change of zero. Omit counter writes for zero net changes. A decrement
to zero deletes the record. A negative result or overflow must never
wrap. Confirm the observations with a check-only transaction before
reporting an arithmetic fault that could be due to a mixed cut.

Submit one guarded Hitch Apply per admitted batch attempt. Guard every
observed primary, shadow and touched count by revision or absence. This
includes guard-only validation on apparent no-ops. A failed guard or a
definite conflict discards that batch plan. Retry with fresh observations
within the retry budget. Never replay an unknown commit. A subsequent
delivery or sweep always starts from newly read state.

## Why guards suffice

The invariant holds in an empty namespace. A primary write changes only
`P` in this model. A successful guarded Apply makes every input equal to
its observation at the validation point, under Hitch revision uniqueness
within one incarnation. Other documents' covering rows do not share the
document's ID. Replacing exactly its old contribution by the new one
therefore preserves both invariants. For an unchanged tuple, the count
is independent of the image's other fields. Concurrent workers touching
a shared counter must validate the same counter, so at most one stale
read-modify-write can succeed. A failed transaction has no effect.
An ambiguous transaction corresponds to one of these outcomes.

After a successful reconciliation the shadow agrees with the primary at
that point. Duplicates and out-of-order events can only reconcile the
current image. After writes quiesce, a successful visit to every key
therefore converges. The bounded-page rebuild reads the primary namespace
including persistent deletion markers. It does not assume a snapshot
across pages. Keep writes and workers paused throughout the [repair](rebuild.md),
including any pauses. After intervening writes start over. A sweep repairs missed events from
a consistent projection. It cannot recover arbitrary out-of-band damage
to derived rows. If a delete physically removed the primary and its
event were lost, the sweep could never discover the obsolete shadow.

## Verification and bounds

A finite check enumerated two documents with four images each (no live
image, two payloads on tuple A, one on B). Each primary and shadow varies
independently. Start with coherent covering rows and counts. For one
document enumerate all four observed primary and shadow images and both
observed counts in `0..2`. Reject mismatched guards on inputs used by the
transition and invalid arithmetic. Compare the resulting covering rows
and counts with a fresh derivation from the updated shadows, and require
the processed shadow to match the current primary.

| Guard omitted | Counterexample |
| --- | --- |
| Primary | The worker observed A before a deletion and installs A after it. |
| Shadow | A stale removal subtracts another document's remaining contribution after the first removal succeeded. |
| Count | A stale count of two is decremented to one after the other document already left, leaving a nonzero count for an empty tuple. |

All three guards preserved the invariants for all 1,216 accepted cases
among 36,864 candidates. Both visit orders converged in all 512 sweeps.
These bounded checks model equality of observed images and counts. Real
revision checks also reject a changed revision with equal contents. The
model assumes atomic guarded Apply, reliable key encoding and exclusive
ownership of the derived families. The worker tests exercise the public
Hitch boundary, including conflict, lost reply and restart behavior.

One document has at most eight indexes. Even moving eight distinct counted
tuples requires at most 18 checks (primary, shadow, 16 counters) and 33
mutations (shadow, 16 covering changes, 16 counters). The primary and
shadow keys are at most 322 bytes each. Covering keys are at most 8,587
bytes and count keys at most 8,331. At most nine copies of a 262,528-byte
document are written. Even allowing each of 51 entries the largest key
and 256 bytes for framing, revision and counter data plus 1 KiB for the
request envelope yields less than 3 MiB. Validate each concrete request
against the actual Hitch entry, key, value and wire limits before dispatch.

## Proof and implementation mapping

The [Lean model](../formal/Projection.lean) uses a distinct finite set of
document keys and a row identity comprising index plus complete typed tuple.
Its exact arithmetic abstracts over the checked unsigned representation.
The [worker](../server/internal/hitchstore/projection.go) and
[regression tests](../server/internal/hitchstore/projection_test.go)
implement and exercise these obligations.

| Lean result | Go boundary | Regression test |
| --- | --- | --- |
| `exact_delta`, `reconcile_exact` | `projectImage` and `applyCountChanges` move contributions and refresh unchanged tuples. | `TestProjectionReplacesImagesAndCountsCompleteTuples` |
| `guarded_reconcile` | `observeProjection` collects guards. `Reconcile` validates primary, shadow and changed counters together. | `TestProjectionRetriesConflictingPrimaryAndSharedCount`, `TestProjectionValidatesMixedCutBeforeReportingUnderflow` |
| `reconcile_idempotent` | A new delivery rereads the latest image after an ambiguous decision. | `TestProjectionUnknownCommitNeedsNewDelivery` |
| `sweep_repairs_gap` | `Rebuild` visits persistent markers and live keys on bounded pages. | `TestProjectionRebuildIncludesMarkersAcrossPages` |

`TestProjectionRejectsInvalidCountWithoutPartialWrites` checks the numeric
and encoding boundary. `TestProjectionLargestSupportedIndexFanout` checks
a full fanout move within the Hitch limits.

## External streaming delivery

[Issue #90](https://github.com/anaregdesign/flashlight/issues/90) replaces polling with server-streaming WatchChanges and keeps AckChanges unary. An external Watch accepts one outstanding range. The [projection worker](projection-pipeline.md) opens a separate multi-range subscription directly. Both use the public SDK and hold no durable offsets locally.

### Counterexamples and revised protocol

1. A consumer applies one of two changes, then dies. Advancing on send or partial processing would skip the second event on reconnect.
2. A replacement worker receives the same range after reassignment. Matching just the offsets would let the prior worker acknowledge the new owner's range.
3. A new event arrives during a lease change. The replacement consumer can receive a larger batch from the same durable position. Only the original assignment pins the range.
4. One long-lived Watch occupies the only unary slot. An otherwise healthy client can never submit its ACK through that Server.

[Watch.lean](../formal/Watch.lean) fixes the scope to one Group and partition. Let `next` be its durable exclusive progress, `count` the number of unacknowledged changes in its outstanding range, and `done` the contiguous prefix successfully processed by the current worker. The ghost frontier `processed` tracks durably handled work across retries. Start at the retained position established by Hitch. For a filtered external Group this proof concerns delivered runs of matching events. The pipeline model separately verifies skips across nonmatches. The guarantee does not cover earlier expired history.

- Resolve the Group from the verified leaf Document URI on both RPCs. A request cannot select the reserved worker Group. A new stream may request the origin. On resume use Hitch's durable position. A successful first frame, including an empty one, establishes readiness. Empty lease heartbeats carry no token, do not advance progress and are never acknowledged.
- Accept one outstanding range of at most 32 events and 128 KiB encoded credit. Validate scope, partition, key, contiguous offsets, payloads and token before exposing any event. Receive, validate and send synchronously with no application queue or read-ahead. The next receive waits for the send to complete. A terminal gap carries offsets only. Stop and reconcile instead of advancing past missing history.
- Process every change in the external delivery. Repeated keys can refer to different events. ACK only after every effect is durable. Cancellation, failed sends, handler failure or a lost stream never produce an implicit ACK. An ambiguous ACK may already have advanced the Group. Retry only the same token within its assignment or resume from durable progress.
- The Hitch SDK reconnects transient transport failures. An outstanding range does not renew its lease on reconnect. Reassignment fences the old token and releases the range without advancing the cursor. A new delivery starts at that cursor after any authorized skip of nonmatching events and may group events differently. Duplicate ACK of the most recent token in its current assignment is harmless. A gap or malformed delivery stops the caller.
- Admit at most `FLASHLIGHT_HTTP_MAX_IN_FLIGHT` watches and independently the same number of unary RPCs including ACK. Both pools honor body limits, authorization and draining. Unary request timeouts remain unchanged. Watches use client cancellation, server drain and bounded response writes so slow readers cannot retain slots indefinitely. There is no unconditional liveness or fairness guarantee.

### Verification boundary

`safe_trace` proves by induction that progress never outruns processed work and the outstanding range fits both credits. `only_finished_ack_advances`, `outstanding_is_stable`, `reassignment_preserves_cursor` and `old_token_fenced` cover early ACK, disconnect and reassignment. `redelivery_can_finish` constructs a successful completion trace given available processing and a valid lease. `separate_admission` proves that even a full watch pool leaves spare unary capacity usable, with a combined bound of twice the configured limit.

The external Watch model assumes valid successful ACKs from Hitch, unique scoped tokens and a consumer that reports success only after durable handling. It does not prove external application behavior, cryptographic security, transport timing or absence of network partitions. Server tests exercise the implementation boundaries, including cross-replica redelivery.
