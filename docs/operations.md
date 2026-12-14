# Operations

Flashlight serves one initialized Hitch Keyspace. It has no local database volume. Keep the Store topology, advertised origins, coordinator credential, Flashlight release, and initializer index catalog in deployment configuration. Reserve the Keyspace for Flashlight; share neither the namespace with raw KV writers nor the coordinator credential with application callers.

## Startup and supervised recovery

- Provision the Hitch cluster and [configure its connection](configuration.md#hitch-connection). Run `flashlight-init` for a new, unused Keyspace only. Start the Server with mTLS and authenticate probes with a separate [probe identity](mutual-tls.md).
- The Server validates the manifest before binding. An absent, invalid, or inaccessible manifest prevents startup. Configure a supervisor with restart backoff; for repeat failures, inspect the target Keyspace, seed origins, credentials, and Store logs. Do not rerun initialization or switch to an empty database as a recovery shortcut.
- `/readyz` returns 204 while the last authenticated manifest check succeeded and the Server is accepting requests, otherwise 503. The check runs about every two seconds with a two-second deadline. It does not check every shard or block Document RPCs on its own. `/livez` reports process liveness independently. Use a known point read and indexed query, routed to representative shards, when diagnosing partial availability.
- A transient Hitch outage can make a running Server unready without terminating it. On shutdown it first reports unready and rejects new Document work, then drains admitted requests for up to `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT`. Keep the orchestrator's stop grace longer than that. Shut down Flashlight before removing Store access during a planned stop.

Bound caller concurrency and deadlines against the [HTTP settings](configuration.md#http-limits-and-deadlines). A report of `CommitOutcomeUnknown`, a lost reply, or a deadline after dispatch requires reconciliation, not automatic replay. On `RESOURCE_EXHAUSTED`, distinguish admission overload from message and transaction limits before retrying or shrinking a batch. Do not split an operation that needs all-or-none semantics.

## Running multiple replicas

Point all replicas at the same initialized Keyspace and configure readiness checks before routing traffic. Session affinity is unnecessary. Each Server reads the records for every Apply attempt from Hitch and keeps no document bodies or revisions between requests. Local key claims coordinate only in-flight operations on that Server. Hitch validates concurrent updates across replicas.

Drain terminating Pods as described above. If a response is lost during a rollout, reconcile the outcome before submitting another write. Routing to a different Pod does not settle an unknown commit.

## Monitor and plan capacity

Use the [Flashlight metrics](../README.md#prometheus-metrics) to separate application RPC latency, admission errors, query decode work, and Hitch SDK Apply outcomes. Watch Store quorum/replica health, unapplied work, and actual filesystem free space using [Hitch's capacity and observability guidance](https://github.com/anaregdesign/hitch/blob/v0.9.0/docs/operations.md#store-capacity-preflight). Full covering documents amplify writes and storage for indexed collections; budget for old and new tuples on updates and for each replica. Deleting a document removes its covering rows in the same transaction. Each deleted ID retains its key, a nine-byte marker and storage overhead until recreation. Account for these rows when sizing List scans and backups. Do not force Flashlight online compaction; reclamation belongs to Hitch.

## Online backup

Hitch v0.9.0 captures a cluster-wide logical backup across all Keyspaces at one pinned timestamp. For a routine backup, leave the Stores online and continue serving traffic. For a storage format transition, drain and fence writes from every tenant before the final cut and keep them fenced through cutover. Follow the [Hitch backup and restore runbook](https://github.com/anaregdesign/hitch/blob/v0.9.0/docs/operations.md#online-backup-and-isolated-restore).

1. Check Store headroom and destination capacity. Use the [backup command settings](https://github.com/anaregdesign/hitch/blob/v0.9.0/docs/configuration.md#cluster-backup-command) to configure the three seed origins, `HITCH_BACKUP_OPERATOR_ID` and matching operator mTLS credentials. Keep the Flashlight coordinator credential separate.
2. Give `hitch-cluster-backup` a new or empty `HITCH_BACKUP_DEST_DIR` and a unique `HITCH_BACKUP_CUT_ID`. Run it against the live Stores. It renews the pin during export and publishes `manifest.json` last. If interrupted, keep the previous complete cut and retry in a new directory.
3. Preserve the completed format-2 cut, including its manifest and 16-byte backup ID, in access-controlled, immutable off-cluster storage. Record the cut ID, manifest digest, Store, SDK and Flashlight versions, Keyspace and last acknowledged source write time. Schedule restore drills to measure recovery time and data loss.

## Restore drill and cutover

Hitch v0.9.0 beta uses Store format 8. Quiesce writes and take a verified logical backup with the source release before changing Store formats. Use fresh volumes and a new cluster incarnation. Stop the old Flashlight processes before cutover and start new ones against the restored cluster.

1. Keep the source and cut intact. Use fresh directories on three bootstrap Stores with the same read-only `HITCH_STORE_RESTORE_BACKUP_DIR` and the same new `HITCH_CLUSTER_INCARNATION`. Omit `HITCH_STORE_SPLITS` and keep `HITCH_STORE_TRAFFIC_SPLIT_MODE=off`. Block ordinary clients from all advertised origins, including established connections. Allow only Store peers, the verifier and isolated probes. Never initialize the restored Flashlight Keyspace.
2. Run [`hitch-verify-restore`](https://github.com/anaregdesign/hitch/blob/v0.9.0/docs/configuration.md#live-restore-verifier) over operator mTLS before any writes or topology changes. Supply the original cut as `HITCH_VERIFY_CUT_DIR`, the configured incarnation input and the exact restore seeds. Keep ingress closed if any check fails.
3. After verification, open the restored Keyspace with the matching Flashlight image. Check representative `Get`, `List` and `Query` results and an update-time-guarded write to a probe document. Follow Hitch's isolated revision-guarded write and restart procedure. Restart the Stores from their retained directories without the cut mounted. Confirm the probe value and revision through a fresh Direct SDK client and isolated Gateway, and check the Flashlight document and covering row again.
4. Record the verified cutoff, elapsed time and any unrecovered changes. Reconcile acknowledged work after the cut and transactions with uncertain outcomes. Disconnect stale clients, discard pre-cutover update-time guards and page tokens, and create fresh clients before opening ingress. Preserve the source and completed cut for rollback and retention.

## Replace a pre-Hitch database

There is no in-place import or format conversion. Keep the old image, directory, and verified backups. If data is needed, quiesce application writes and read it with the matching old release. Preserve full typed bodies during export and replay through the Document API into a separately initialized Keyspace. Do not assume JSON preserves typed dates, timestamps, or large numbers. Transfer in transactions small enough for the new storage budget, and compare keys, typed values, and representative queries before cutover. New records receive new timestamps; invalidate old cursors and guards. Do not point the old and new services at the same storage or remove the source as part of initialization.
