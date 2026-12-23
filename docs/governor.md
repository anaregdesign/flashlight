# Projection admission and foreground latency

[Issue #113](https://github.com/anaregdesign/flashlight/issues/113) gives
each projection or rebuild process a shared admission gate. All assigned
partitions in that process compete for the same slots. Each replica has
its own budget. Account for all replicas and any overlapping maintenance
when sizing a deployment.

## What the gate controls

One permit covers a reconciliation attempt, from primary and shadow reads
through counter reads and the guarded Apply verdict. Release it on every
exit. A definite conflict, a retry after backoff and each child of a locally
oversized plan require fresh admission. Release the parent before starting
either child. An unknown commit outcome stops the operation. The gate has no
authority to retry, ACK, change ownership or extend an assignment.

Set the limits using the [command configuration](configuration.md).
`FLASHLIGHT_PROJECTION_CONCURRENCY` ranges from 1 to 4 and
`FLASHLIGHT_PROJECTION_BATCH_KEYS` from 1 to 16 distinct keys.
The default values are 4 and 16. The gate reserves `4 + batch size` MiB
per active attempt, including partial batches.
`FLASHLIGHT_PROJECTION_WORK_MIB` must fit one reservation and cannot
exceed the default of 80 MiB. The hard slot
limit is the smaller of configured concurrency and the number of whole
reservations that fit. For example, a 40 MiB budget with 16 keys permits
two attempts. With eight keys it permits three, assuming concurrency four.

These reservations estimate encoded work. Allow 4 MiB for one submitted
Apply and 1 MiB per key for two record images of up to 262,528 bytes each
and one copy each of up to 16 covering keys and 16 counter keys of up to
8,587 bytes. The latter account for old and new tuples of eight indexes.
Validate the actual request independently before dispatch. Provision
additional memory for decoded Protobuf objects, maps, temporary plans,
scans, duplicate stream frames, SDK buffers and goroutines. Measure RSS
with representative payloads and assignment counts. A work budget alone
cannot enforce a container memory limit.

`FLASHLIGHT_PROJECTION_MIN_INTERVAL` sets the minimum interval between
starts. It ranges from zero (default) to one second. Idle time
accumulates no credits. For example, 20 ms permits
one immediate start from idle and at most 50 starts per second thereafter.
One start may entail several reads and an Apply. Streams, management,
scan pages and ACKs have separate costs. Waiting callers queue in order
and can cancel without spending a permit. Only the first waiter needs a
timer. A tighter limit drains in-flight work before admitting new work.

A failed guard or an invalidated BatchGet read view triggers a one-second cooldown from the latest
conflict. During cooldown, allow one concurrent attempt with a minimum
interval of at least 10 ms. This reduces repeated collisions on popular
count tuples. Unrelated partitions in the same process also slow down.
Other processes still compete through Hitch guards. Recheck the cooldown
and sample at each admission, including retries. The [admission contract](storage-contracts.md#admission)
defines the time boundaries and their units.

## Foreground feedback

Optionally set `FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE` to an absolute
local path and `FLASHLIGHT_PROJECTION_APPLY_BUDGET` to a foreground Apply
p95 budget from 1 µs to 1 minute in whole microseconds. With neither
setting, feedback is disabled. With only one, startup fails.
A trusted publisher writes one complete JSON object per sample. This
example represents a measured p95 of 18.5 ms.

```json
{"unix_ms":1797768000000,"p95_us":18500}
```

For one Server, mount a dedicated local directory writable by that
Server and readable by the worker under the same UID. Set
`FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE=/run/flashlight/apply.json` on
the Server. On the worker, set
`FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE=/run/flashlight/apply.json`
and, for example, `FLASHLIGHT_PROJECTION_APPLY_BUDGET=20ms`. Use only
one publisher per file. The Server refuses an existing symlink, public
file or unrecognized contents. A private file from a previous run of
this publisher is valid. Use a dedicated path outside all credential
and checkpoint directories.

Every five seconds the Server takes the nearest-rank p95 of at most
the latest 1,024 completed Apply handlers since the previous sample,
including errors, across all local namespaces. The sample end is the
time of capture. The Server skips empty windows and logs publication
failures. A previous file can remain visible until the reader considers
it stale. No handler performs file I/O. This sample covers only the
publishing Server and excludes admission rejections and client transport
time.

Use the sample window end in positive Unix milliseconds and a positive
integer latency in microseconds. Write exactly these two fields, once
each, in at most 256 bytes including whitespace. Replace a regular file
atomically using a temporary file in the same directory. Restrict write
access to the publisher. A publisher can aggregate observed Apply
latencies across the relevant Servers using the
[RPC duration histogram](../README.md#prometheus-metrics). Select
`method="Apply"` and combine bucket rates before computing p95. Round
up to whole microseconds. Choose a window and update cadence that reflect
the workload. Never refresh a timestamp for an old sample. If there are
no observations, remove the file or let it expire.

Opening the governor validates one initial sample. With feedback enabled,
each projection runtime registers one dormant Control Task. A pending
admission requests a refresh only when the last sample is at least one
second old; requests coalesce and reads are limited to one per second.
Admission is rechecked against sample age after refresh. With no waiting
projection work there are no recurring reads. The Task reserves one Control
and 1 MiB. In a combined serving process, `LinkServingSamples` can connect
the governor directly to the serving runtime's published buffer; split
deployments continue to use the external sample file.

| Signal | Admission policy |
| --- | --- |
| `disabled` | Use configured limits, subject to cooldown. |
| `healthy` | A valid sample at or below budget allows normal operation after cooldown. |
| `high` | A valid sample above budget reduces admission to one slot and at least 10 ms between starts. |
| `stale` | A sample older than 30 seconds uses the same reduced limits. |
| `invalid` | Startup before the first sample, missing or unreadable files, invalid JSON or values and future timestamps use the reduced limits. A failed poll replaces the last healthy result. |

The configured interval still applies if it is longer than 10 ms. Invalid
feedback preserves a path for the worker to make progress. Slower service
can increase Group lag or exhaust protected retention and backpressure
writers. Monitor ACK progress, worker errors and Store Outbox occupancy
together with foreground latency. Ensure that peak service time including
queueing and retries fits the assignment window. Verify recovery after
overload and a lost feedback source under the intended replica count.
This control cannot guarantee a latency target or an ACK before expiry.

## Verification

[Governor.lean](../formal/Governor.lean) models serialized admission and
completion with arbitrary overlapping work. Its three passes cover the
following counterexamples and obligations.

| Pass | Counterexample | Result |
| --- | --- | --- |
| Shared budget | Independent partition gates overbook the process. A parent waiting for its child while retaining the only permit deadlocks. | `capacity_bounds` and `estimated_images` check the hard limits and encoded estimate. |
| Per-attempt pacing | A quick retry bypasses a limit on outer batches. Reducing concurrency below current occupancy cannot revoke active permits. | `starts_spaced`, `retry_rechecks_time`, `drain_first` and `safe_trace` bound every start and total reservations over any finite trace. |
| Live feedback | Saturating subtraction treats a future timestamp as fresh. A sample can expire while an attempt waits. | `fast_requires_recent`, `stale_or_slow`, `conflict_slows`, `healthy_recovers` and `reduced_progress` check signal handling and eligibility when idle. |

`CapacityValid` checks resource bounds. `Valid` also enforces the one-second
maximum configured interval. `Reachable.grant` derives the policy from the
cooldown and current signal. `limited_grant` enforces the reduced limit
and spacing together. `conflict_retry_boundary` excludes a second start
at 2 ns after a start at 0 ns and a conflict at 1 ns. With the defaults
the next start can occur at 10 ms.

The proof assumes one shared gate, one release per successful admission,
valid batch sizing, monotonic scheduling time and accurate wall clocks
for feedback. It abstracts file reads to signal values. The proof does
not establish Go equivalence, scheduler fairness, memory use by the
runtime, signal quality or eventual throughput. The
[projection pipeline](projection-pipeline.md) still governs transaction
and delivery correctness.
