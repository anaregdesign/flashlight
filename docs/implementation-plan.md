# Implementation and verification

Flashlight owns the public document API, immutable index catalog, and construction of guarded mutations. Hitch owns the ordered replicated Keyspace and transaction execution. The [database specification](database-design.md) defines the implemented contract. The previous embedded database plan is [historical](https://github.com/anaregdesign/flashlight/blob/d1a33cab2274818f10c3373005e9687fa648fb77/docs/implementation-plan.md), not a maintenance runbook for Hitch deployments.

| Area | Verification |
| --- | --- |
| API and typed values | Go tests cover field masks, conditional batches, typed values, authorization, contention, and error mapping. Buf lint, format, and regeneration protect the wire schema and bindings. |
| Atomicity, budget, index rows, and time | The [Lean model](database-design.md#5-formal-model-and-verification) proves invariants at the storage boundary. Go regressions exercise parallel progress while an SDK submission is blocked, waiter cancellation, stale marker retries across Servers, clock rollback, exact encoding limits, mixed reads, covering updates and uncertain commits. |
| Live storage | `scripts/check-hitch.sh` uses the shipped commands and three pinned Hitch Stores. It exercises independent and competing writes, cross-shard operations, empty List pages after deletion, refusal to initialize a populated namespace, readiness recovery, and durable reopen. CI runs it on pull requests; the release workflow runs it against the published image. |
| Change delivery and projection | [Projection model and tests](projection-engine.md) check guarded updates and convergence. The [live fixture](../server/integration/changes_test.go) uses two Servers with timed Hitch v0.9.0 retention to check redelivery, cross-replica ACK, stale reads before worker startup, updates and deletes during consumption, and a stopped-worker gap followed by rebuild. It does not establish retention until ACK. See [retention choices](changes.md#provision-the-feed). |
| Recovery procedure | Follow the [restore drill](operations.md#restore-drill-and-cutover) in an isolated environment before depending on a new deployment for recovery. A process restart test does not certify backup, restore, or disaster recovery. |
| Performance | Use [paired workload captures](../benchmarks/README.md#paired-runs) for regressions and report actual measurements with provenance. The [historical reports](benchmarks/) characterize Tarp, not Hitch. |

Track changes and limitations in [Flashlight Issues](https://github.com/anaregdesign/flashlight/issues). Keep source-level verification with the changed contract. For an engine capability or performance gap, follow the [storage boundary](database-design.md#storage-engine-boundary).
