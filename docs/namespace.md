# Flashlight Namespace

[Issue #145](https://github.com/anaregdesign/flashlight/issues/145) tracks
this target contract. The implementation at
[`cba955d`](https://github.com/anaregdesign/flashlight/tree/cba955d68be9975fc8834e18fd24fe4e3e984ec9)
still uses Database. This breaking release starts with empty storage.

The caller selects `flint`. Flashlight resolves `flashlight.flint`. The
public path is **Namespace → Collection → Document**. The same Namespace
may be used in other products. Their data and commits stay independent.

## Glossary

The [Go SDK](../sdks/go/contract.md#glossary), [hosting](hosting.md#glossary),
[authentication](authentication.md#glossary) and [storage](storage-contracts.md#glossary)
terms still apply.
[Camp](https://github.com/anaregdesign/camp/issues/1) maintains the
[shared examples and worker contract](https://github.com/anaregdesign/camp/blob/937d008a51b0f63c72fc5014b4fa1bbfb50dc9b0/docs/specification.md).
The NS references below identify those requirements.

| ID | Term | Meaning | FL-NS |
| --- | --- | --- | --- |
| FN01 | Database | Current public selector equal to a registered Hitch Keyspace name. | 01, 02 |
| FN02 | Namespace | Logical name grouping Collections, secondary indexes and change progress. Replaces Database at the same level. | 01–05 |
| FN03 | Binding | The pair of the fixed product `flashlight` and one Namespace. | 01–05 |
| FN04 | Keyspace | Dedicated Hitch storage destination of one Binding. | 01, 02, 03, 05 |
| FN05 | Registry | Validated set of Bindings fixed at startup. | 01, 02 |
| FN06 | SharedWorkerPool | Process-wide background execution budgets and scheduling supplied by Camp. | 04 |
| FN07 | Step | One bounded unit of projection work that returns control to the scheduler. | 04 |

## Requirements

**FL-NS-01** Resolve one Hitch Keyspace per Binding (NS-01, NS-02, NS-04).
Replace the Database selector with one Namespace.
Build a nonempty Registry in Flashlight. Require a full ASCII match of
`^[a-z][a-z0-9-]*$` for each Namespace. Concatenate the literal
`flashlight.` and the unchanged name. The prefix takes 11 bytes, leaving
1–53 bytes for the Namespace within Hitch's 64-byte limit. Reject duplicate
entries, missing references and invalid names before opening storage.
Never trim, normalize, truncate or infer a name.

Only the product and Namespace select the Keyspace. Remove Environment
and Application as routing and configuration dimensions.
No deployment setting, certificate, header or path can add another scope.
Two clients choosing `flint` on the same cluster select the same destination.
Use distinct names or separate clusters when independent storage is needed.
The standalone commands and public hosting package use the same resolver.
Report exact reservations to [Carabiner](https://github.com/anaregdesign/carabiner/issues/3)
before opening storage. Serving and projection may reference the same
Binding. Reject competing owners. Require exact Hitch grants on every Store
and on the Gateway when used. Check the existing manifest before serving.

**FL-NS-02** Select data explicitly (NS-03, NS-05). Require the logical
`namespace` on all eight [Document operations](../pb/proto/flashlight/v1/document.proto)
including `Get`, `BatchGet`, `List`, `Query`, `Apply`, `Count`, `WatchChanges`
and `AckChanges`, even with one entry. Use the same selection for Direct
and Remote calls and in the Go and TypeScript SDKs. Use logical names
for serving, initialization, projection, management and rebuild. Resolve
one Binding per operation through the Registry. Reject omitted, malformed
or unregistered names before touching the target data or advancing progress.

Delete the Database API and settings, raw Keyspace overrides,
compatibility-only adapters, aliases, fallback codecs, dual reads and
dual writes. Generate and test only the new contract. Never infer a default.

Keep existing mTLS, Document, metrics, probe and change Group grants.
All Document callers can use all registered Namespaces. A Group selects
change progress only. The calling service authorizes the end user before
invoking Flashlight. Never introduce a Namespace grant or issue a
credential per Namespace. Keep untrusted clients off the service route.

**FL-NS-03** Preserve the data boundary (NS-05). Confine each read,
query, count, guard, secondary index and atomic Apply to the Keyspace
of the selected Namespace.
Bind page tokens to the originating Binding, operation, query and history.
Check change tokens against the Binding, Topic, Group, partition, history
and assignment. Reject a mismatch, including after reassignment, without
moving progress. A replica change alone preserves valid continuations.
Keep [external watches](changes.md) separate from the reserved projection Group.

**FL-NS-04** Share projection capacity (NS-12 to NS-14).
Today [one projection handle](hosting.md#hosting-a-projection-worker)
runs until shutdown. Expose bounded Steps using the same product logic
standalone and hosted. Keep `flashlight` independently runnable for RPCs.
The separate `flashlight-project` process owns one SharedWorkerPool.
Under Carabiner, borrow the host's pool. An RPC-only process creates none.
Neither standalone command depends on Carabiner or a sibling product.

Use event-driven projection. Track the Binding, assignment and durable
progress in Flashlight. Camp receives opaque scheduling keys. Charge child
work, idle readers, control operations, queued work and retained bytes
against the shared budgets. Bound registration metadata separately.
Reuse connections for the same endpoint, credentials and role.
Adding a Namespace must not add a dedicated worker, stream reader, timer,
queue or connection. Rotate receive opportunities and inspect uncovered
partitions fairly. Keep pending work through queue saturation. Never scan
all Documents on a timer or occupy a worker while waiting for delivery.

Preserve the [projection pipeline](projection-pipeline.md) limits, including
the outstanding window of at most 4 ranges, 64 events and 256 KiB per
partition. Reserve enough credit for replay. Recheck ownership before
`AckCompleted` and acknowledge only the contiguous completed prefix.
Stop on an uncertain Apply without retrying it or advancing progress.
On shutdown stop intake and join active work before releasing slots or
clients. Only the owner closes the pool.

## Provisioning and restart

**FL-NS-05** Initialize fresh storage once (NS-04, NS-05, NS-10, NS-11).

1. Register the Namespace and validate its Binding. For Flint, provision
   `flashlight.flint` on a fresh cluster or as a new empty Keyspace.
   Set the exact grants and provision any required Topic and Group in
   the Hitch messaging policy before cluster bootstrap.
2. Run the dedicated initializer on the empty Keyspace with the intended
   secondary indexes and optional change feed. Reject initialization
   over a populated Keyspace. If the result is uncertain, inspect the
   manifest before taking further action.
3. Open only initialized destinations. Verify the manifest and required
   feed policy before accepting traffic or projection work. On startup
   failure release resources already acquired and stay unready.
4. Restart against the same Keyspace. Recheck the manifest, assignment
   and Group position. Resume processing from durable progress. Never
   run the initializer during startup or recovery.

## Verification

These acceptance tests describe the target. The proposed behavior still
requires implementation and verification.

| FL-NS | Accept | Reject or interrupt |
| --- | --- | --- |
| 01 | Resolve `flint` to `flashlight.flint` standalone and hosted. Accept 53 ASCII letters. | 54 letters, empty, `Flint`, `1a`, `a_b`, `a.b`, non-ASCII, whitespace, raw Keyspace or duplicate. |
| 02 | One authenticated Document caller selects two registered names. | Omit the selector or supply an unknown name on all eight RPCs. Verify zero target effects. |
| 03 | Store different values for the same Collection and Document ID in two Namespaces. Read each through a replacement replica. | Cross a page token or ACK between them. Verify no data disclosure and unchanged progress. |
| 04 | Compare 1 and 10 Namespaces at fixed limits during idle, load and cancellation. With one worker, allow B to run while A backs off. | Lose ownership mid-batch, miss a wakeup or stop during delivery. No early slot reuse or stale ACK. Recover from durable progress. |
| 05 | Initialize an empty Keyspace, write a document and interrupt projection. On restart verify that document, its indexes and Group progress through another replica. | Reject repeated initialization, a missing manifest or incompatible feed policy. Keep the service unready on failure. |

Prove that the two-component encoding is injective and fits within
64 bytes. Compare the Lean model with the resolver and projection decisions.
Exercise both Hitch routes, standalone commands and the public hosting API.
Measure active workers, streams, control operations, queue
entries, bytes, goroutines, timers and connections. Include startup failure,
drain and retry under the race detector. Record evidence in the
[verification record](verification.md) before release.
