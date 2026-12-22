# Managed projection assignment

[Issue #113](https://github.com/anaregdesign/flashlight/issues/113) changes how
the controller and managed workers inspect assignments. [Provisioning and
recovery](managed.md) describe the administrative actions. [The pipeline
contract](projection-pipeline.md) defines the durable assignment, token
and cursor rules. Data delivery stays push driven.

## Control scan

Each controller owns one scan at a time. The projection process
[rechecks individual assignments on its shared pool](projection-pipeline.md#delivery-and-bounds).

Within one scan, up to eight lanes issue requests. Lane `k` visits positions
`k, k+8, …` in the input. Each position has its own result slot. A process
joins all lanes and validates the responses before acting. This gives at
most 32 sequential calls per lane per page of 256 partitions. It also increases
the possible peak request rate at Hitch. The cap applies to scan calls
in one process and excludes data stream traffic and other processes.

The first scan starts immediately. A process waits a random 8–12 seconds
between full scans to spread load. If each Inspect finishes within `T`,
the RPC work along a lane plus this wait takes at most `ceil(partitions / 8) × T + 12 seconds`.
Scheduling, Pod discovery, conditional writes, targeted scans and draining
old subscriptions take additional time. Measure recovery from the loss
of a worker until its replacement acknowledges a delivery. Include the
controller and worker observation delays in the protected retention budget.

The controller requires a complete valid vector from one cluster
incarnation and a complete Pod list. A successful empty roster parks
the Group. A failed read, partial discovery or malformed response cannot
authorize a plan. A changed roster uses the individual inspected revisions
for CAS. A lost control reply can hide a committed partition, even if
zero writes were confirmed. After a transient failure or competing
assignment, the continuous controller re-inspects every partition before
attempting another plan. One-shot calls return failures to the operator.
Invalid policy, cluster identity changes, authorization failures and
protocol errors require intervention.

## Worker handoff

At registration Flashlight pins the cluster incarnation and checks the feed
policy. [The managed receiver](projection-scale.md) watches assignments and
inspects each selected principal and generation. An uncovered partition
stays outside the delivery set. On a transient failure a new Step must
recheck ownership. A permanent failure stops the pool. One task owns at most
one Step at a time, including during cancellation. A Step must finish before
another can start. No cached assignment authorizes a replacement.

A worker that loses ownership can still finish a guarded update. Hitch
fences its old ACK, even if the same owner returns. A worker stops on an
unknown Apply outcome, including one observed during drain. Projection
updates and cursor advances follow separate decisions.

## Formal review

[Assignment.lean](../formal/Assignment.lean) extends the
[Pipeline model](../formal/Pipeline.lean). The following review passes
preceded implementation.

| Pass | Counterexample | Refined rule and checked statements |
| --- | --- | --- |
| 1. Scan and CAS | Replies arriving as `[7,3]` reverse the revision guards for `[3,7]`. Treating a failed Inspect as revision zero could match a real Group. | Index slots by input position and require a complete validated vector. See `bounded_scan`, `unique_position`, `incomplete_vector`, `mixed_clusters`, `failed_discovery`, `exact_vector` and `stale_cas`. |
| 2. Reassignment | A worker observes generation 8 while draining generation 6 and then loses ownership before the drain ends. Returning to the same owner also leaves the old token stale. | Wait for task completion and inspect again. See `cached_assignment_can_be_wrong`, `no_overlap`, `fresh_after_drain`, `stop_on_failure` and `token_after_return`. |
| 3. Partial failure | The last response can be lost after a committed assignment. A transient error can hide a permanent error if only the first failure is used. | Preserve each cursor, re-read the CAS vector and check all failures. See `partial_keeps_cursor`, `lost_reply`, `retry_cannot_mask_failure`, `clean_scan` and `scan_work`. |

Run `lake build Assignment` in `formal/`. The model assumes truthful
Inspect results, valid policy checks, a complete roster when discovery
succeeds, monotonically advancing revisions within an incarnation and
Hitch's guarded assignment and ACK contract. It abstracts network calls
as completed observations and joins as ordered events. It does not prove
Go implementation equivalence, Kubernetes readiness, fairness, a wall
clock deadline or eventual recovery under repeated failures.
