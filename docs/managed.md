# Managed projection workers and subscription policies

[Flashlight #94](https://github.com/anaregdesign/flashlight/issues/94) uses the [Hitch subscription contract](https://github.com/anaregdesign/hitch/blob/v0.23.1/docs/design/subscriptions.md). A Group has one independent cursor and one assignment per partition. Kubernetes balances Document RPCs across stateless Servers. Hitch holds the assignment, retention policy and cursor. The operator process discovers workers and submits assignments. Workers use coordinator credentials in Direct mode and matching client credentials in Gateway mode. [Configure principal bindings](hitch.md#authorize-the-route) on each Gateway and grant the three principals Keyspace access on each Store.

## Bootstrap and provision

Use a manager for each logical Namespace. Set `FLASHLIGHT_NAMESPACE=flashlight` on the manager and initializer. The Server and worker process use `FLASHLIGHT_NAMESPACES='["flashlight"]'`. Multiple Namespaces share one worker pool and one Hitch client per worker process. Reserve the Topic for explicit Flashlight publications. On every Store of a **new** cluster, use identical bootstrap settings. This example grants the `server` coordinator permission to publish and protects the `projector` coordinator's Group from offset zero. The Topic also offers replay up to one hour or 1 MiB per partition, whichever expires first.

```sh
export HITCH_STORE_KEYSPACE_GRANTS=coordinator/server=flashlight.flashlight,coordinator/projector=flashlight.flashlight,operator/ops=flashlight.flashlight
export HITCH_STORE_MESSAGING='[{"keyspace":"flashlight.flashlight","id":"changes","partitions":4,"publishers":["server"],"groups":{"flashlight-projections":["projector"]},"protected_groups":["flashlight-projections"],"retention_bytes":1048576,"retention_millis":3600000}]'
```

Use [the initializer](changes.md#initialize-and-run) with `FLASHLIGHT_CHANGES='{"topic":"changes","partitions":4,"collections":["tickets","users"]}'` and at least one asynchronous index. Supply this same feed to the manager. Keep the operator identity separate. In a dedicated provisioning job with the [manager environment](configuration.md#subscription-manager), before admitting writes, run

```sh
FLASHLIGHT_SUBSCRIPTIONS='[
  {"group":"audit","principal":"server","retention":"protected","start":"origin"},
  {"group":"dashboard","principal":"server","retention":"replay","start":"earliest","collection":"tickets"}
]' flashlight-manage
```

- `principal` names the Store coordinator. In Gateway mode its ID matches the authorized client certificate. Map each external caller's verified URI to the correct Group in `FLASHLIGHT_TLS_CHANGE_GROUPS` on every Server. The selector restricts deliveries to explicit publications and optionally the complete encoded Collection prefix. It grants no access and cannot restrict Document reads. Filtered readers can see offset gaps **between** deliveries.
- `origin` requires offset zero, `earliest` selects the readable floor, and `latest` selects the exclusive tail at creation of each partition. A replay reader that later falls below its floor must reconcile explicitly. Its progress does not pin log storage. A pure `retain_until_ack` queue cannot admit replay readers.
- Each protected Group can fill the partition and eventually block publishing. Filters still require an active reader to advance past excluded events. Size for skew, the largest event, outage duration and catch-up. Use replay only for consumers able to resynchronize.
- The command only creates absent Groups. It skips identical active policies, refuses expired, conflicting or deleted Groups, and never seeks. A rerun cannot change a starting position. Creation and assignment operate partition by partition. After partial failure, inspect the affected Group and rerun the same configuration. Keep writers stopped until all required positions exist. Never reuse old cursors on a fresh cluster.
- Use Hitch operator tooling to inspect any deliberate administrative change. Archive operator requests, results and deployment records externally. Moving a protected cursor or releasing protection requires a separate reviewed operation. The reserved projection Group must remain protected, unfiltered and free of NACK quarantine.

## Explicit assignment

For a one-time roster, set the manager variables and run

```sh
FLASHLIGHT_PROJECTION_PRINCIPAL=projector \
FLASHLIGHT_PROJECTION_WORKERS='["worker-a","worker-b"]' flashlight-manage
```

On separate workers using the projector credentials, start one process per consumer name. Omit `FLASHLIGHT_PROJECTION_PARTITION`.

```sh
FLASHLIGHT_PROJECTION_PRINCIPAL=projector \
FLASHLIGHT_PROJECTION_CONSUMER=worker-a flashlight-project
```

Repeat the manager command with the new complete roster when a process leaves. An empty array parks every partition and preserves the protection obligation. Deleting a process does not release its assignment. Use a single source for the roster. For a simple unmanaged deployment omit the principal and assign a static partition to each worker before any managed assignment. Parking a managed Group keeps it managed.

## Kubernetes discovery

Run a single `flashlight-manage` controller in the worker namespace using a dedicated ServiceAccount. Grant only the namespaced Pod `list` permission. Restrict who can create or label Pods in this namespace. Mount the operator key only into the controller. Use a separate ServiceAccount with token automount disabled for workers. Give all worker Pods the same authorized Hitch principal and a unique UID.

The following fragments assume preconfigured Hitch connection variables and read-only credential mounts. Use the same Flashlight Server image as the serving Pods.

```yaml
# Controller Role rules. Bind this Role to the controller ServiceAccount.
rules:
  - apiGroups: [""]
    resources: ["pods"]
    verbs: ["list"]
---
# Controller container
name: controller
command: ["/usr/local/bin/flashlight-manage"]
env:
  - {name: FLASHLIGHT_NAMESPACE, value: flashlight}
  - {name: FLASHLIGHT_CHANGES, value: '{"topic":"changes","partitions":4,"collections":["tickets","users"]}'}
  - {name: FLASHLIGHT_PROJECTION_PRINCIPAL, value: projector}
  - {name: FLASHLIGHT_PROJECTION_SELECTOR, value: "app=flashlight-project,cluster=primary,namespace=flashlight"}
---
# Worker container. Put all three labels above on the Pod template.
name: worker
command: ["/usr/local/bin/flashlight-project"]
env:
  - {name: FLASHLIGHT_NAMESPACES, value: '["flashlight"]'}
  - {name: FLASHLIGHT_PROJECTION_PRINCIPAL, value: projector}
  - name: FLASHLIGHT_PROJECTION_CONSUMER
    valueFrom:
      fieldRef:
        fieldPath: metadata.uid
```

The controller reads the projected namespace, CA and rotating token from the standard ServiceAccount volume. It lists Pods over HTTPS at `kubernetes.default.svc` and includes only Running, Ready, nonterminating Pods. Keep the selector specific to one worker pool, namespace and cluster. Each page is limited to 256 Pods and 8 MiB. Keep one resourceVersion and a 1 MiB budget for UID and continuation metadata across pages. A failed or truncated discovery leaves assignments untouched. Expired continuations restart discovery on the next control pass. See [layout and assignment](projection-scale.md). Timeouts, network outages, throttling and server failures defer discovery. Rejected credentials, invalid selectors and invalid Pod lists stop the controller. A successful empty observation parks every partition. Ensure worker readiness can succeed before the first assignment.

## Recovery and verification

1. Each controller pass reads the full vector of Hitch control revisions in one cluster incarnation, then obtains the roster. It hashes the principal and sorted consumer names into the audit reason. If all partitions already record the same assignment revision and digest the pass issues no writes. Otherwise it uses the greatest observed roster revision plus one, the inspected CAS vector and SDK `Rebalance`. Revision exhaustion stops new plans.
2. The SDK selects each winner by rendezvous hashing. A stale plan can commit a prefix before a competing change. After a temporary failure or competing assignment, the next pass re-inspects all partitions and reconciles from the durable state. A policy or protocol error stops reconciliation. A stable winner keeps its generation. Ownership changes invalidate old tokens without advancing the cursor. Controller restart loses no durable state. Do not run independent controllers with different desired rosters.
3. All Namespaces share one [pool](projection-pipeline.md#delivery-and-bounds). Validate the assignment before receiving a range and again before acknowledging it. Hitch fences the ACK if ownership changed.
4. The controller runs [bounded control scans](assignment.md). Allow for discovery, assignment notification, reopening the delivery set, RPC timeouts and drain when sizing retention.

[Controller tests](../sdks/go/direct/management/controller_test.go) cover incomplete discovery, policy drift, partial rebalance and restart. [Scan tests](../sdks/go/direct/management/scan_test.go) cover concurrency, CAS ordering and retry decisions. [Step tests](../sdks/go/direct/hitchstore/scheduled_test.go) cover ownership loss, generation pinning and unknown commit handling.
