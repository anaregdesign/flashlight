# Projection layout and assignment

[Issue 148](https://github.com/anaregdesign/flashlight/issues/148) extends
[assignment](assignment.md) and [rebuild](projection-pipeline.md).

## Glossary

| Term | Meaning |
| --- | --- |
| Projection position | A Namespace's Hitch Keyspace, Topic, partition and reserved Group |
| Layout pin | Incarnation, Topic routing revision and partition count for that Keyspace and Topic |
| Coverage | Exactly the ordered positions from zero to the pinned count exclusive, with a valid protected subscription at each position |
| Roster | A complete, distinct set of eligible consumers at one discovery revision |
| Assignment fence | The inspected Group generation and the assignment epoch on the delivered frame in the pinned incarnation |

### FL-PROJ-SCALE-01

Pin the authorized Topic before planning. Read all positions in pages of
at most 256 with at most eight calls active. Retain one uint64 CAS guard
per position, bounded by Hitch's 1 MiB revision vector. Bound worker
identities independently by Hitch's 1 MiB plan allowance including 16
bytes per worker plus principal and consumer lengths. A Kubernetes
continuation is valid only for the same resourceVersion. Reject cycles,
invalid pages, incomplete replies and duplicate identities. Do not apply
a partial observation as an empty roster. Discovery is external.

### FL-PROJ-SCALE-02

Pin routing_revision in the manifest. An omitted revision selects the
initial revision 1. A changed layout requires a fresh manifest at a
drained boundary. Never infer a replacement revision. Publish, subscribe,
inspect, rebalance and ACK within this layout. Ordinary WatchChanges
continues to require only its reader grant. Inspect the whole authorized
projection layout before a new or resumed rebuild and before completion.
Checkpoints include the manifest digest and cluster incarnation. Partial
plans resume by inspecting each CAS guard afresh, including after a lost
reply. An empty roster parks the Group. A return to the same consumer
cannot redeem the old ACK token.

### FL-PROJ-SCALE-03

Standalone and shared hosting use the same startup checks and Camp tasks.
A managed worker watches assignments across all Namespaces using one
Receiver. SubscribeMany reads only assigned positions. Bound concurrent
frames and reconciliations across the deployment process. A blocked
reconciliation holds its own credit. Stop and join old work before
rebuilding the set. The reserved Group advances only after successful
guarded reconciliation and fence checks. Static projection jobs borrow
ordinary stream slots for bounded reads so unrelated work can run when
stream slots are scarce. Observations are sparse with validated partition
numbers. When Namespaces share a partition number, the process sums
counters for that number and reports the latest sampled gauges. Raw consumer identities are never metric labels.

## Verification

| ID | Lean | Go |
| --- | --- | --- |
| FL-PROJ-SCALE-01 | bounded_scan, layout_exact, page_progress | TestLeanScale, TestScaleRoster, TestScaleLayout |
| FL-PROJ-SCALE-02 | lost_reply, token_after_return, stale_layout | TestScaleLayout, TestRebuildLayout, TestManagedFence |
| FL-PROJ-SCALE-03 | simultaneous_limit, unique_position, no_overlap | TestScaleIsolation, TestScaleProjection |

Assume a nonreused Hitch incarnation, a monotone routing revision and
durable server validation of conditional writes and ACKs. The arithmetic
and state machine proofs do not establish transport availability, clock
bounds, storage durability or operator discovery accuracy.
