# Operations

Flashlight serves one initialized Hitch Keyspace. It has no local database volume. Keep the Store topology, advertised origins, coordinator credential, Flashlight release, and initializer index catalog in deployment configuration. Reserve the Keyspace for Flashlight; share neither the namespace with raw KV writers nor the coordinator credential with application callers.

## Startup and supervised recovery

- Provision the Hitch cluster and [configure its connection](configuration.md#hitch-connection). Run `flashlight-init` for a new, unused Keyspace only. Start the Server with mTLS and authenticate probes with a separate [probe identity](mutual-tls.md).
- The Server validates the manifest before binding. An absent, invalid, or inaccessible manifest prevents startup. Configure a supervisor with restart backoff; for repeat failures, inspect the target Keyspace, seed origins, credentials, and Store logs. Do not rerun initialization or switch to an empty database as a recovery shortcut.
- `/readyz` returns 204 while the last authenticated manifest check succeeded and the Server is accepting requests, otherwise 503. The check runs about every two seconds with a two-second deadline. It does not check every shard or block Document RPCs on its own. `/livez` reports process liveness independently. Use a known point read and indexed query, routed to representative shards, when diagnosing partial availability.
- A transient Hitch outage can make a running Server unready without terminating it. On shutdown it first reports unready and rejects new Document work, then drains admitted requests for up to `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT`. Keep the orchestrator's stop grace longer than that. Shut down Flashlight before removing Store access during a planned stop.

Bound caller concurrency and deadlines against the [HTTP settings](configuration.md#http-limits-and-deadlines). A report of `CommitOutcomeUnknown`, a lost reply, or a deadline after dispatch requires reconciliation, not automatic replay. On `RESOURCE_EXHAUSTED`, distinguish admission overload from message and transaction limits before retrying or shrinking a batch. Do not split an operation that needs all-or-none semantics.

## Monitor and plan capacity

Use the [Flashlight metrics](../README.md#prometheus-metrics) to separate application RPC latency, admission errors, query decode work, and Hitch SDK Apply outcomes. Watch Store quorum/replica health, unapplied work, and actual filesystem free space using [Hitch's capacity and observability guidance](https://github.com/anaregdesign/hitch/blob/v0.5.0/docs/operations.md#store-capacity-preflight). Full covering documents amplify writes and storage for indexed collections; budget for old and new tuples on updates and for each replica. Deleting a document removes its covering rows in the same transaction, not necessarily its physical bytes immediately. Do not force Flashlight online compaction; reclamation belongs to Hitch.

## Quiesced backup

A Hitch v0.5.0 cut is cluster-wide, not a backup of one Flashlight Keyspace. Coordinate downtime with every tenant of the affected cluster. The [pinned Hitch runbook](https://github.com/anaregdesign/hitch/blob/v0.5.0/docs/operations.md#quiesced-backup-and-restore) and [backup command configuration](https://github.com/anaregdesign/hitch/blob/v0.5.0/docs/configuration.md#cluster-backup-command) are authoritative for the Store procedure.

1. Check headroom. Disable and drain automatic split admission, stop new topology work, and withdraw Direct SDK and Gateway ingress. Stop or drain Flashlight and any other coordinators, including existing connections.
2. Restart all source Stores with the same unique `HITCH_STORE_BACKUP_CUT_ID`, retaining their original identities and directories. Wait for in-flight topology work, unresolved intents and replication lag to drain. Gracefully stop all Stores while fenced so they seal the cut.
3. Run `hitch-cluster-backup` on the stopped directories, writing to a new destination. The command must acquire the Store directory leases, so do not mount those directories read-only. Keep the previous completed cut until capture and verification succeed. A destination without `manifest.json` is not a completed cut. Copy the completed cut to access-controlled, off-cluster storage and retain it immutably.
4. Record the cut ID, manifest digest, Store/SDK and Flashlight versions, Keyspace, and last acknowledged source write time. Resume the source by removing the cut setting as described by Hitch. Schedule backups and retention against your recovery objectives and measure actual restore time; a capture alone is not a live restore verification.

## Restore drill and cutover

1. Keep the source Stores and cut untouched. Restore the same completed cut onto fresh Store directories with a new `HITCH_CLUSTER_INCARNATION` and `HITCH_STORE_RESTORE_BACKUP_DIR`. Omit the source cut setting and explicit splits. Isolate the restore network from all ordinary clients, even those with existing connections or cached origins. Do not initialize the restored Flashlight Keyspace.
2. Run [`hitch-verify-restore`](https://github.com/anaregdesign/hitch/blob/v0.5.0/docs/configuration.md#live-restore-verifier) using the exact restore settings and operator mTLS while the destination is isolated, before writes or topology changes. It verifies the whole cluster and its contents, not Flashlight document semantics.
3. After successful verification, open the restored Keyspace with the matching Flashlight image on the isolated network. Verify representative `Get`, `List`, and `Query` results and a revision-guarded write on a designated probe record. Follow Hitch's restart-and-read probe procedure and confirm the Flashlight document and covering row still agree after reopen. Record elapsed time, verified cutoff, and any unrecovered application changes. If a check fails, keep ingress closed.
4. Reconcile acknowledged work after the cut and transactions with uncertain outcomes. Switch clients to the target, disconnect stale clients, and discard pre-cutover update-time guards, page tokens, and cached transaction observations. Resume only once the destination and network policy are verified. Preserve the source and the completed cut until the rollback and retention requirements are met.

## Replace a pre-Hitch database

There is no in-place import or format conversion. Keep the old image, directory, and verified backups. If data is needed, quiesce application writes and read it with the matching old release. Preserve full typed bodies during export and replay through the Document API into a separately initialized Keyspace. Do not assume JSON preserves typed dates, timestamps, or large numbers. Transfer in transactions small enough for the new storage budget, and compare keys, typed values, and representative queries before cutover. New records receive new timestamps; invalidate old cursors and guards. Do not point the old and new services at the same storage or remove the source as part of initialization.
