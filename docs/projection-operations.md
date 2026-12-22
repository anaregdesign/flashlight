# Projection operations contract

[Issue #113](https://github.com/anaregdesign/flashlight/issues/113) extends
[the guarded pipeline](projection-pipeline.md). Direct and Gateway use the same
rules. The data and operator roles stay separate. A Server still serves all
registered namespaces. A projection process shares one pool and one governor across Namespaces. A manager or rebuild targets one Namespace.

## Decisions and counterexamples

1. First error wins can lose a sibling's uncertain Apply. Retrying if *any*
   batch is transient can hide bad data. Join every started batch before
   deciding. Rank unknown Apply above permanent failure, then cancellation,
   retry and success. An uncertain Apply stops the process without an ACK,
   including during drain. A malformed or absent success decision also
   counts as uncertain. Results from completed siblings can remain visible.
   A later operator restart reads fresh state and never resubmits a saved
   transaction. No automatic skip, NACK or quarantine.
2. Counting only stream errors misses a persistent denial during BatchGetKeys
   or Apply. Classify SDK outcomes at their boundary. Fail closed on malformed
   records, policy, invalid arguments, permissions, invalid arithmetic, gaps,
   oversized single keys and unrecognized errors. Reinspect a changed
   assignment. Definite conflicts discard the plan and allow fresh reads,
   including the inner three-attempt loop. A live worker can then retry
   conflicts locally with exponential jitter for up to one second between
   attempts. Availability, deadlines, explicit remote exhaustion or continued
   contention allow stream reopen with jitter in the upper half of a doubling
   1 to 10 second window. Reset only on confirmed ACK. Never retry the same
   unknown Apply. A retryable lost ACK can reopen from durable progress.
   The SDK can already retry the identical token vector. Rebuild exits on
   exhausted attempts, leaving its last confirmed checkpoint.
3. A smaller batch size with unchanged stream credit can exceed the four
   result slots and allow a 64-start wave to outlive a 30 second lease.
   Set per-position credit to four times the key limit (at most 64)
   within one 256 KiB range. Managed delivery reserves up to eight
   frames per Receiver. Deduplicate before splitting. One process-wide
   [governor](governor.md) admits every attempt including retries and children,
   releasing the parent before recursion. An optional Server file producer
   publishes nearest-rank p95 of at most the latest 1024 completed Apply
   handler calls per five-second interval, including errors, across local
   namespaces. Round up to microseconds. Do not refresh an empty sample.
   Use a single trusted writer or supply an aggregate externally. Progress
   requires enough capacity and stable ownership to finish before lease expiry.
   Waiting is cancellable. Overload never authorizes an early ACK.
4. Subtracting an ACK from a separately observed tail can underflow. Compute
   lag using only one valid Inspect response and publish its observation time.
   Failed samples never refresh that timestamp. A zero lag and even a recent
   ACK cannot establish source freshness. Inspect Hitch Outbox metrics too.
   A scrape never reads Hitch, changes admission or advances a cursor.

## Monitoring scope

Enable the [loopback Prometheus listener](configuration.md#background-metrics) on the background command
and authenticate the local scraper with its own metrics certificate over mTLS. Managed workers and the manager
reuse assignment observations. When Namespaces share a partition number,
counters add across them and gauges show the latest sample. A static worker with metrics enabled also
samples its own partition periodically. An external consumer belongs to its
own operator. Never label by namespace contents, Group, worker UID, token or
error string. Only the configured projection partitions (0–131071) and fixed
categories are needed. Last ACK time and event totals describe confirmed
local ACK replies, not exactly-once effects. A process exit may precede a
scrape. Alert on exits and keep process logs. No worker metric gates /readyz.

[Assignment](assignment.md) defines the control scans, CAS vector and drain.
[Rebuild](rebuild.md) defines a stationary source, scope checks and atomic
publication. Both use guard-based recovery and preserve Group progress.

## Formal boundary

[Operations.lean](../formal/Operations.lean) first rejects early failure
selection and single-signal health. The second pass relates the classification
to the pipeline's ticket, bounds wave slots, and separates fresh observations
from mixed samples. The join operates on final per-key verdicts. A batch
failure blocks its whole wave. The success of an unprojected key is vacuous.
The pipeline theorem still requires an exact current ticket. These proofs
assume correct SDK outcomes, complete key coverage, valid ordered log positions
and the existing [storage assumptions](database-design.md). Go tests cover
mapping, cancellation, scheduling and transport. No proof assumes a latency
guarantee or bounds the Go heap by the encoded planning budget.

## Refinement after fault injection

A further pass checks three boundary cases in Operations.lean.

- A stream abort can precede a restore. Pin the first validated incarnation
  through every static worker reopen. Managed workers enter with a pin.
  An aborted Inspect, a changed incarnation or a gap in a protected range
  stops that run. A stream abort can still trigger a fresh pinned Inspect.
  This fence does not authorize live restores. Stop all clients for cutover.
- A reply with a missing revision for a Put or an out-of-range failed check
  is not a reliable decision. Accept a revision exactly when the request
  contains a Put. Retry a failed guard only for a valid check index.
- Publishing after all scan lanes join could make an expired sample appear
  fresh. Timestamp each observation on receipt and publish the scalar fields
  together. ACK observations remain independent.

## Read contention during validation

A Gateway workload repeatedly updating one key exposed another distinction.
A multi-shard BatchGet can return Hitch `ErrReadViewChanged` before the
worker calls Apply. Discard every observation in that attempt. Treat this
specific read error as a conflict, including cooldown and fresh admission.
A generic aborted data request cannot establish that the read view changed.
Do not apply this exception to an Apply response or an incarnation fence.
The Lean results `retry_read_only` and `retry_does_not_certify_read`
separate these cases and preserve the stronger verdict of a failed sibling.
