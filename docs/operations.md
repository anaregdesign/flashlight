# Operations

Flashlight serves one initialized Hitch Keyspace per registered database. Use the same `FLASHLIGHT_DATABASES` list on every replica. A failed manifest check for any database affects readiness for the entire endpoint. It has no local database volume. Keep the Hitch route, Store origins or Gateway endpoint, data client credential, Flashlight release, initializer index catalog, optional feed and Hitch messaging policy in deployment configuration. Reserve the Keyspace for Flashlight; share neither the namespace with raw KV writers nor the data client credential with application callers.

## Startup and supervised recovery

- Provision the Hitch cluster and [configure its connection](configuration.md#hitch-connection). Run `flashlight-init` for a new, unused Keyspace only. Start the Server with mTLS and authenticate probes with a separate [probe identity](mutual-tls.md).
- For [change delivery](changes.md), provision matching Store policy before bootstrap. For asynchronous indexes run one static worker per partition or a [managed worker pool](managed.md) per database. Keep the projection Group protected and unfiltered. With timed retention, start external consumers before admitting writes. Use `RequireOrigin` when starting a new Group that needs offset zero. Without it a first subscription can begin at the oldest retained offset after expiry.
- The Server validates every manifest before binding. An absent, invalid, or inaccessible manifest prevents startup. Configure a supervisor with restart backoff; for repeat failures, inspect the target Keyspace, Hitch route, credentials, Gateway and Store logs. Do not rerun initialization or switch to an empty database as a recovery shortcut.
- Authorized `GET` and `HEAD` requests to `/livez` and `/readyz` return an empty body and `Cache-Control: no-store`. Liveness returns 204 as long as the process can respond, even during drain.
- `/readyz` returns 204 while every registered database passed its latest authenticated manifest check and the Server is accepting requests, otherwise 503. Each authenticated probe checks the manifests on demand with up to eight simultaneous reads and a shared 1.5-second deadline. Bursts share results for 500 ms. The readiness metric shows the latest observation. Without probes there are no manifest health reads. This check excludes consumer lag and individual shard health. It does not block Document RPCs on its own. Use a known point read and indexed query, routed to representative shards, when diagnosing partial availability.
- A transient Hitch outage can make a running Server unready without terminating it. On shutdown it first reports unready and rejects new Document work, then drains admitted requests for up to `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT`. Keep the orchestrator's stop grace longer than that. Shut down Flashlight before removing Store access during a planned stop.

Bound caller concurrency and deadlines against the [HTTP settings](configuration.md#http-limits-and-deadlines). A report of `CommitOutcomeUnknown`, a lost reply, or a deadline after dispatch requires reconciliation, not automatic replay. On `RESOURCE_EXHAUSTED`, distinguish admission overload from message and transaction limits before retrying or shrinking a batch. Do not split an operation that needs all-or-none semantics.

## Running multiple replicas

Point all replicas at the same set of initialized Keyspaces and configure readiness checks before routing traffic. Session affinity is unnecessary. Keep change Group bindings and the outbound Hitch principal consistent across replicas. Each Server reads the records for every Apply attempt from Hitch and keeps no document bodies or revisions between requests. Local key claims coordinate only in-flight operations on that Server. Hitch validates concurrent updates across replicas.

Drain terminating Pods as described above. If a response is lost during a rollout, reconcile the outcome before submitting another write. Routing to a different Pod does not settle an unknown commit.

## Monitor and plan capacity

Use the [Flashlight metrics](../README.md#prometheus-metrics) to separate application RPC latency, admission errors, query decode work, and Hitch SDK Apply outcomes. Watch Store quorum/replica health, unapplied work, and actual filesystem free space using [Hitch's capacity and observability guidance](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/operations.md#store-capacity-preflight). Full covering documents amplify writes and storage for indexed collections; budget for old and new tuples on updates and for each replica. Deleting a document removes synchronous covering rows in the same transaction. Asynchronous rows remain visible until reconciliation. Budget for the projected image, covering rows, counters and pending changes. Each deleted ID retains its key, a nine-byte marker and storage overhead until recreation. Account for these rows when sizing List scans and backups. Do not force Flashlight online compaction; reclamation belongs to Hitch.

Monitor worker exits, pending publications and Group lag by partition. Keep the proxy idle timeout above the 15-second heartbeat with room for network and election delays. Ensure it forwards streaming responses without buffering. Reconnects may land on any healthy Server. Every Server must use the same policy, Keyspace, Group bindings and Hitch principal. On shutdown drain traffic, then allow clients to reopen interrupted watches. Never infer a successful ACK from a closed stream. Timed retention can discard unacknowledged notices. On protected Topics, one stalled Group can eventually block writes. See [retention policy and sizing](changes.md#provision-the-feed) and [gap recovery](changes.md#recover-after-a-gap).

### RPC metrics migration

Server v0.15.0 uses the [shared Prometheus contract](prometheus.md). The admission rejection counter now has a `pool` label. `unary` and `watch` each have their own `FLASHLIGHT_HTTP_MAX_IN_FLIGHT` slots. The `watch` pool serves only `WatchChanges`. Use separate alerts to detect a saturated pool while the other has space.

Both gauges reflect the actual admission semaphore. A slot stays occupied through decoding, handler execution and response writes. The HTTP measurements apply to known Document paths. The Connect handler measurements exclude rejections before dispatch. A watch contributes one completion when the stream ends. Bare context cancellation and deadline errors now report `canceled` and `deadline_exceeded`. The RPC histogram adds finite buckets through 120 seconds. Group latency queries by Server version during a mixed rollout to keep bucket sets consistent.

To keep a per-target rejection rate grouped by reason across versions, sum across pools. `overloaded` means the selected pool was full. `body_limit` reflects an oversized declared body. `draining` means the Server was closing.

```promql
sum without (pool) (rate(flashlight_rpc_admission_rejections_total[5m]))
```

Inspect the occupied fraction of each pool on each target.

```promql
flashlight_rpc_admission_in_flight / flashlight_rpc_admission_capacity
```

## Monitoring background work

Enable [background metrics](configuration.md#background-metrics) on each worker, controller and rebuild process. For example, set `FLASHLIGHT_METRICS_LISTEN_ADDR=127.0.0.1:9101` on a worker, mount its inbound TLS files and set `FLASHLIGHT_TLS_METRICS_CLIENT_URIS='["spiffe://apps/metrics"]'`. Include the IP SAN `127.0.0.1` on the listener certificate. Give the sidecar its own client certificate with that single metrics URI SAN. From the sidecar, check access with

```sh
curl --fail --cacert /tls/server-ca.pem --cert /tls/metrics.pem --key /tls/metrics-key.pem \
  https://127.0.0.1:9101/metrics
```

Keep the endpoint private. Add cluster, database, role and instance labels in the scraper. Watch process exits and collect logs independently because a job can finish or fail between scrapes. Server readiness excludes projection progress.

### Interpreting the metrics

The [background registry](../sdks/go/direct/operations/metrics.go) reports Go and process statistics and the following measurements. Partition series use the numeric `partition` label. Each managed worker and controller samples the same Group. Select one fresh source per partition for lag and storage. Summing across those replicas would count the same backlog repeatedly. A static worker with metrics enabled observes its own partition. Scrapes themselves issue no Hitch requests.

| Metrics | How to use them |
| --- | --- |
| `flashlight_projection_inspect_timestamp_seconds`, `flashlight_projection_invalid_observations_total` | Check the Unix time of the latest valid partition sample before interpreting lag. Inspect failures can leave earlier values visible. Investigate discarded samples and missing series. |
| `flashlight_projection_lag_events`, `flashlight_projection_oldest_pending_seconds`, `flashlight_projection_pending_bytes` | Compare the distance from the durable Group cursor to the Topic tail, age of pending events and pending bytes. Lag uses a single Inspect response. |
| `flashlight_projection_retained_bytes`, `flashlight_projection_capacity_bytes` | Compare total retained Topic bytes and capacity for the partition, including retention caused by other Groups. Budget enough headroom for discovery, recovery, catch-up and the largest arriving event. |
| `flashlight_projection_assigned`, `flashlight_projection_running` | The first gauge reports a managed assignment at inspection. The second reports a local subscription task, including drain. Static workers can be running with no managed assignment. |
| `flashlight_projection_acked_events_total`, `flashlight_projection_ack_timestamp_seconds` | Events covered by confirmed ACK replies and Unix time of the last local confirmation. ACK series can be absent before the first delivery. Check backlog before treating silence as a stall. |
| `flashlight_projection_scan_success_timestamp_seconds`, `flashlight_projection_scan_duration_seconds`, `flashlight_projection_scans_total`, `flashlight_projection_rebalances_total` | Track successful full control passes, their duration histogram, scan outcomes and controller Rebalance submissions. Both counters use `result="success"` or `result="error"`. Partial rebalances count as errors. |
| `flashlight_projection_attempts_total`, `flashlight_projection_conflicts_total`, `flashlight_projection_retries_total`, `flashlight_projection_unknown_commits_total` | Separate reconciliation attempts and read-view or guard conflicts from retries, which also include streams and control passes. Investigate every unknown commit before restarting. |
| `flashlight_projection_in_flight`, `flashlight_projection_waiting`, `flashlight_projection_concurrency_limit`, `flashlight_projection_reserved_bytes` | Compare running and queued attempts with the effective limit and encoded reservation. Running work can exceed a newly reduced limit while it drains. Check container RSS separately. |
| `flashlight_projection_min_interval_seconds`, `flashlight_projection_contended`, `flashlight_projection_feedback` | Check effective start spacing, conflict cooldown and [foreground feedback](governor.md#foreground-feedback). The current `state` is one of `disabled`, `healthy`, `high`, `stale` or `invalid`. |
| `flashlight_projection_rebuild_pages`, `flashlight_projection_rebuild_records`, `flashlight_projection_rebuild_complete` | Confirmed nonempty pages, records including deletion markers, and completion of the sweep. Totals include resumed progress. Check the job exit and [rebuild instructions](rebuild.md) before resuming writers. |

### Alerts and diagnosis

Choose thresholds from the protected retention budget and tolerated index staleness. For example, this PromQL expression selects pending work older than 30 seconds at a continuously running controller with a sample less than 45 seconds old. Replace the job label and thresholds with those for your deployment.

```promql
(flashlight_projection_oldest_pending_seconds{job="projection-controller"} > 30)
and (flashlight_projection_lag_events{job="projection-controller"} > 0)
and (time() - flashlight_projection_inspect_timestamp_seconds{job="projection-controller"} < 45)
```

- Alert separately on missing targets, stale samples, repeated control errors and unassigned partitions when workers should be active. Check Pod readiness, the selector and the controller's permission to list Pods. A successful empty roster parks every partition and keeps the retention obligation.
- For rising lag with a running worker, compare ACK rate, retries, conflicts and admission limits with foreground Apply p95. Inspect the sample publisher if feedback stays invalid or stale. An idle publisher skips empty windows. Check other protected Groups if retained bytes remain high after projection catch-up.
- On an uncertain Apply, preserve the logs and inspect current documents and derived state before any explicit restart. Never replay the original transaction or advance the cursor manually. On an expired position, use [gap recovery](changes.md#recover-after-a-gap). A rebuild cannot restore lost history.

**Check the source Outbox even when Group lag is zero.** A committed publication can still be waiting for the Hitch Relay. Inspect [Hitch v0.19.0 Store metrics](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/design/messaging.md#observability) on all voters.

1. `hitch_store_outbox_bytes` covers pending and reserved bytes on local shard leaders. Nonzero `hitch_store_outbox_unsampled_leaders` means accounting is incomplete, especially after restart or ownership changes.
2. `hitch_store_outbox_oldest_observed_unix_millis` reports the oldest queue-head admission seen in the current or previous Relay scan, including prepared time for two-phase commits. Zero means no observation. For positive values, divide by 1,000 before subtracting from the current Unix time in seconds.
3. Compare the rate of `hitch_store_relay_failed_attempts_total` with `hitch_store_relay_handoffs_total` for confirmed retirements. Growing source queues with little Group lag warrant checking Relay errors and destination capacity. Store totals span queues, so verify the affected path with a known write and its asynchronous Query or Count.

### Kubernetes handoff check

For [#113](https://github.com/anaregdesign/flashlight/issues/113), a local Direct-mode check used one kind node (Kubernetes v1.37.0), a controller with namespaced Pod list permission, two worker Pods, one protected partition and three Hitch v0.17.0 Store containers on the same Docker host. Two single-Put Apply calls created two distinct tickets, one before and one after deleting the active Pod. The first ACK and Count of one were verified before deletion.

From starting `kubectl delete pod`, deletion was confirmed at 0.47 s. After the second write, Count still returned one at 0.52 s. Polling metrics at 150 ms intervals plus scrape time observed the new assignment at 8.58 s, the remaining worker's first ACK at 9.40 s and a controller lag sample of zero at 16.81 s. Count reached two by 9.42 s. This single observation covers controlled Pod deletion on one host. Test multi-host failures, Gateway routing and retention under your own workload before choosing a recovery target.

## Online backup

Hitch v0.19.0 captures a cluster-wide logical backup across all Keyspaces at one pinned timestamp. For a routine backup, leave the Stores online and continue serving traffic. For a storage format transition, drain and fence writes from every tenant before the final cut and keep them fenced through cutover. Follow the [Hitch backup and restore runbook](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/operations.md#online-backup-and-isolated-restore).

1. Check Store headroom and destination capacity. Use the [backup command settings](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/configuration.md#cluster-backup-command) to configure the three seed origins, `HITCH_BACKUP_OPERATOR_ID` and matching operator mTLS credentials. Keep Flashlight data credentials separate.
2. Give `hitch-cluster-backup` a new or empty `HITCH_BACKUP_DEST_DIR` and a unique `HITCH_BACKUP_CUT_ID`. Run it against the live Stores. It renews the pin during export and publishes `manifest.json` last. If interrupted, keep the previous complete cut and retry in a new directory.
3. Preserve the completed format-6 cut, including its manifest and 16-byte backup ID, in access-controlled, immutable off-cluster storage. Record the cut ID, manifest digest, Store, SDK and Flashlight versions, registered Keyspaces and last acknowledged source write time for each database. Schedule restore drills to measure recovery time and data loss.

## Restore drill and cutover

[Hitch v0.19.0](https://github.com/anaregdesign/hitch/blob/v0.19.0/README.md#quickstart) requires a fresh cluster with Store format 12 and logical backup format 6. For an upgrade from an older format, stop writers, resolve unknown transactions, drain Outboxes and required Groups, verify their positions and preserve the original cluster and backup. [Transfer typed application records](admin.md#replace-an-older-format) into an initialized fresh cluster. Reconcile external effects and publications caused by the copy before cutover. Old ACK tokens, offsets, guards and page tokens cannot be transferred. Never roll Store binaries across this boundary or restore an incompatible manifest.

For a same-format restore from a verified format-6 backup, use fresh volumes and a new cluster incarnation. Stop the old Flashlight processes before cutover and start new ones against the restored cluster.

1. Keep the source and cut intact. Use fresh directories on three bootstrap Stores with the same read-only `HITCH_STORE_RESTORE_BACKUP_DIR` and the same new `HITCH_CLUSTER_INCARNATION`. Omit `HITCH_STORE_SPLITS` and keep `HITCH_STORE_TRAFFIC_SPLIT_MODE=off`. Block ordinary clients from all advertised origins, including established connections. Allow only Store peers, the verifier and isolated probes. Never initialize a restored Flashlight Keyspace.
2. Run [`hitch-verify-restore`](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/configuration.md#live-restore-verifier) over operator mTLS before any writes or topology changes. Supply the original cut as `HITCH_VERIFY_CUT_DIR`, the configured incarnation input and the exact restore seeds. Keep ingress closed if any check fails.
3. After verification, open every restored database with the matching Flashlight image. For each database, check representative `Get`, `List` and `Query` results and an update-time-guarded write to a probe document. Follow Hitch's isolated revision-guarded write and restart procedure. Restart the Stores from their retained directories without the cut mounted. Confirm the probe value and revision through a fresh Direct SDK client and isolated Gateway, and check the Flashlight document and covering row again.
4. Record the verified cutoff, elapsed time and any unrecovered changes. Reconcile acknowledged work after the cut and transactions with uncertain outcomes. Disconnect stale clients, discard pre-cutover update-time guards and page tokens, and create fresh clients before opening ingress. Preserve the source and completed cut for rollback and retention.

For a feed, use the original Store messaging policy on all restore voters. Keep workers and external consumers stopped during isolated verification. Before reopening consumer access, reconcile external effects against the cut and discard old ACK tokens. Open fresh streams using the restored Group positions. Check asynchronous Query and Count after catch-up and use [rebuild](changes.md#recover-after-a-gap) when necessary. Neither a restored cut nor a sweep recovers expired event history.

For explicit data transfer between releases, see [Administration](admin.md#replace-an-older-format).
