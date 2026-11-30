# Single-node operations

Keep one Server process attached to the database volume. Set `FLASHLIGHT_DATA_DIR` to the intended directory and run `flashlight` with `FLASHLIGHT_OPERATION=init` to initialize it. The parent directory must exist. Set `FLASHLIGHT_OPERATION=serve` or omit it to serve the initialized or restored database. Use the original data path on restarts and container replacement.

## Supervised recovery

Use `GET /readyz` for traffic admission and `GET /livez` for process liveness. A successful probe returns HTTP 204. A Server that is starting, fenced, or draining is unready. A fence initiates a drain and results in a nonzero process exit. Configure a supervisor to restart it on the same volume. In Docker, use a policy such as `--restart on-failure:5` and alert on repeated restarts or a stopped container. Inspect persistent startup failures, including a missing database or a volume still held by another process. [Docker restart policy](https://docs.docker.com/engine/containers/start-containers-automatically/)

After reconnecting a volume or restarting a Server for recovery, use an authenticated client when mutual TLS is configured. Wait for `/readyz`, then make a bounded `Get` of a known deployment document and confirm its body and expected revision. Record time from termination through drain, directory lease release, reopen, and the successful validation read. Set the supervisor's stop grace period to cover HTTP drain and storage close on the target volume.

See the [configuration reference](configuration.md) for HTTP timeouts, request admission, and shutdown settings. Use `flashlight_rpc_admission_rejections_total`, RPC in-flight and duration, and storage lock wait to distinguish admission pressure from a storage commit failure. When an `Apply` response is lost after the write started, reconcile with `Get` before any retry.

## Scheduled off-host backup

Choose a recurring quiet window based on the deployment's recovery point objective (RPO) and downtime budget. For example, run one backup every night at 02:00 UTC. The worst recoverable data age includes both the schedule interval and delay through the next successful verification. Track the measured time between stopping the Server and resuming validated traffic separately.

Use a dedicated archive filesystem backed by storage independent of the database host. Select a filesystem that supports Tarp's directory publication and sync semantics. A separate volume on the same host provides an isolation boundary for a drill, but it shares that host's failure domain. If the archive service uses object storage, stage and publish an immutable generation, then verify the downloaded image before recording it as recoverable. [Tarp backup and restore requirements](https://github.com/anaregdesign/tarp/blob/v0.17.0/docs/durability.md#L355-L392)

The reference [backup script](../ops/offline-backup.sh) targets a Linux Docker host running the container layout in the README. Before stopping the Server, it checks that the Flashlight entrypoint runs the `serve` operation with `/data/db` on the root of a named volume mounted at `/data` without nested mounts. Use a persistent container name. The script requires Bash 4 or later, Docker, `mountpoint`, and `flock`. Run it as a privileged local operator or scheduled service with Docker access and permission to create and assign ownership on the archive mount. Keep traffic paused or withdrawn by readiness during the stop and restart. Schedule other maintenance outside this window or acquire the same host lock.

Install the script at a stable path, then set its environment variables when running it.

```sh
FLASHLIGHT_BACKUP_SERVER_CONTAINER=flashlight \
  FLASHLIGHT_BACKUP_ARCHIVE_MOUNT=/srv/flashlight-archive \
  FLASHLIGHT_BACKUP_TEXTFILE_DIR=/var/lib/node_exporter/textfile \
  /usr/local/sbin/flashlight-offline-backup
```

For example, on a host with its scheduler configured for UTC, an entry in `/etc/cron.d` can run the installed script daily.

```cron
FLASHLIGHT_BACKUP_SERVER_CONTAINER=flashlight
FLASHLIGHT_BACKUP_ARCHIVE_MOUNT=/srv/flashlight-archive
FLASHLIGHT_BACKUP_TEXTFILE_DIR=/var/lib/node_exporter/textfile
0 2 * * * root /usr/local/sbin/flashlight-offline-backup
```

The script stops the Server, captures a new image directly on the archive, and restarts the same container. It then verifies that image and records the cutoff timestamp, verification timestamp, exact committed sequence, and Server image reference and ID in the sibling `verified` file. It publishes the two timestamps through the node_exporter textfile collector after verification. Treat directories without a `verified` record as failed or incomplete generations. If Tarp reports uncertain backup publication, inspect and verify that generation before deciding whether to retry into a new destination.

Keep verified generations immutable and restrict archive access to recovery operators. Define retention against the RPO and delayed detection of accidental deletion or corruption. For example, retain 14 daily verified generations and verify a selected generation through a restore drill before removing older ones. Keep the code or release tag that can read the archive because the v0 formats may change.

Configure node_exporter with `--collector.textfile.directory=/var/lib/node_exporter/textfile`. The example alert allows two hours after a nightly job for verification and operator response. Substitute the actual instance label and set the cutoff limit to the deployment's RPO in seconds. A missing series also alerts. [node_exporter textfile collector](https://github.com/prometheus/node_exporter#textfile-collector) · [Prometheus alerting rules](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/)

```yaml
groups:
  - name: flashlight-backup
    rules:
      - alert: FlashlightVerifiedBackupStale
        expr: |
          (time() - flashlight_backup_last_verified_timestamp_seconds{instance="db-01:9100"} > 26 * 60 * 60)
          or absent(flashlight_backup_last_verified_timestamp_seconds{instance="db-01:9100"})
          or (time() - flashlight_backup_last_verified_cutoff_timestamp_seconds{instance="db-01:9100"} > 26 * 60 * 60)
          or absent(flashlight_backup_last_verified_cutoff_timestamp_seconds{instance="db-01:9100"})
        for: 10m
```

Use the Admin API to schedule online backups when a deployment needs to keep the Server running. The Admin archive holds both the durable operation catalog and the verified images. Ensure recovery infrastructure can access it independently of the source database and measure backup duration, foreground write p99, filesystem headroom, and delayed reclamation before settling on a schedule. Practice restore on separate infrastructure. [Admin API backup and recovery](admin.md#retain-and-restore-a-backup)

## Restore drill and cutover

1. Choose a recorded verified generation. Start the recovery timer when the failure or drill begins. Record the generation's cutoff and sequence, and retrieve the matching released Server image. Preserve the source database and the archive.
2. From isolated recovery infrastructure, verify the archived image again and restore to a new volume through the same version of the container. The target path under the new volume must be absent and its parent must exist.

   ```sh
   generation=/srv/flashlight-archive/flashlight-RECORDED-GENERATION
   docker volume create flashlight-restored
   docker run --rm --mount "type=bind,source=$generation,target=/archive,readonly" \
     --env FLASHLIGHT_OPERATION=verify-backup \
     --env FLASHLIGHT_BACKUP_DIR=/archive/image \
     "$image"
   docker run --rm --mount type=volume,source=flashlight-restored,target=/data \
     --mount "type=bind,source=$generation,target=/archive,readonly" \
     --env FLASHLIGHT_OPERATION=restore \
     --env FLASHLIGHT_BACKUP_DIR=/archive/image \
     "$image"
   ```

3. Start a Server using the new volume with traffic disabled. Wait for readiness and compare known document bodies and revisions against the expected backup cut. Check a representative `List` or `Query` after enabling secondary indexes. Confirm that post-cut changes are absent in a drill.
4. Keep client traffic paused until the old Server is stopped and the restored database is validated. Reconcile or invalidate application state newer than the cutoff, then switch clients to the restored Server. Discard stale revisions, page tokens, and unresolved `Apply` attempts as described in the recovery contract.
5. Record time spent retrieving and restoring the generation, time until validated service, and the recoverable data age at failure. Compare service time with the recovery time objective (RTO) and data age with the RPO. Run drills after material changes in image version, data size, or storage path.

## Disk pressure

Scrape `node_filesystem_avail_bytes` for the filesystem that contains the database. It measures space available to non-root processes. Resolve the Docker volume to its host storage and check the target mount and exporter filters. Alert on a missing series for that mount. If storage enforces a lower quota than the filesystem capacity, monitor the quota as well. Observe `tarp_selected_data_bytes`, pending reclaim, pinned retired DATA, the engine's advisory `tarp_compaction_write_reserve_bytes`, compaction errors, capacity write errors, and commit latency and outcome together. [node_exporter filesystem collector](https://github.com/prometheus/node_exporter/blob/master/collector/filesystem_common.go)

Set the critical threshold to leave the larger of the engine write reserve plus the largest admitted write and the measured staging budget for the chosen recovery action. Add headroom for simultaneous backup or compaction where applicable. For offline compaction, base staging on live DATA, parity, index and metadata rather than the size of the files expected to be reclaimed. Set the warning higher by the measured peak net disk growth multiplied by the scrape, alert hold, and operator response time. Recalibrate after deploying secondary indexes or a change in write patterns.

For example, a workload with a 40 GiB recovery budget, 2 GiB/min net growth, and a 15-minute response window could warn at 70 GiB and page at 40 GiB. Substitute the values and labels measured in the deployment.

```yaml
groups:
  - name: flashlight-capacity
    rules:
      - alert: FlashlightDiskHeadroomLow
        expr: node_filesystem_avail_bytes{instance="db-01:9100",mountpoint="/srv/flashlight-data"} < 70 * 1024 ^ 3
        for: 2m
      - alert: FlashlightDiskHeadroomCritical
        expr: node_filesystem_avail_bytes{instance="db-01:9100",mountpoint="/srv/flashlight-data"} < 40 * 1024 ^ 3
      - alert: FlashlightDiskMetricMissing
        expr: absent(node_filesystem_avail_bytes{instance="db-01:9100",mountpoint="/srv/flashlight-data"})
        for: 2m
      - alert: FlashlightCapacityWriteError
        expr: sum by (instance, reason) (increase(flashlight_storage_write_capacity_errors_total[5m])) > 0
```

The capacity counter distinguishes a filesystem out-of-space error (`filesystem_full`), an exhausted quota (`quota`), and a Tarp space limit (`reserve`). Consult `flashlight_storage_commit_outcomes_total` and `flashlight_storage_fenced` for the operation's commit and recovery state. A capacity error before publication can leave the batch unapplied. If publication is uncertain, the Server fences the handle and the caller must reconcile after recovery.

When the warning fires, reduce write or maintenance pressure, confirm the actual mount and quota, then add space or remove only operator-owned content outside the database. Never delete physical database files to recover headroom. Run offline compaction only after providing staging space and preserving a verified backup. Return traffic after the intended database reopens and known acknowledged writes are readable.

Repeat the drill on a disposable, bounded volume in the target container environment. Seed acknowledged documents and save their revisions, then use a two-document `Apply` workload at the measured peak until the warning fires and writes fail. Record available bytes and commit outcomes as the workload crosses each threshold. Optionally add removable ballast outside the database directory to test filesystem exhaustion after crossing the alert threshold. Restore free space, restart with the same volume, and verify the original body and revision plus the all-or-none state of each interrupted batch. Repeat with active secondary indexes to measure write amplification and verify `Query` after reopen.

## Local validation

An arm64 Docker Desktop drill restored 301 synthetic documents from a 67,621,449-byte DATA set at committed sequence 301. The source container spent 0.354 seconds stopped. Verification and restore took 0.677 seconds. Verification, restore, readiness, and comparison of original document bodies and revisions took 0.945 seconds in total. A subsequent source write was absent after restore. An indexed repeat restored sequence 603 with 602 live storage keys, including index entries. It verified both matching rows in a compound index query after restore. The archive and recovery volumes were separate mounts in the same local VM. Measure the same steps against the deployment's independent archive and recovery objectives.

Two 64 MiB tmpfs drills each committed 130 batches of two documents of approximately 220 KiB. One used a compound secondary index. Prometheus rule replay with the observed available bytes, a 24 MiB warning, and a 500 ms hold fired at 6.750 seconds. Writes failed at 10.761 seconds without the index and 10.818 seconds with it. Both recorded a `filesystem_full` capacity error and a `not_applied` commit. A read at exhaustion triggered the fence and the Server exited. Removing an 8 MiB ballast file restored headroom. The Server reopened the same volume, preserved acknowledged bodies and revisions, and showed neither failed document or its index entry until the batch was retried. This measured application recovery on a disposable volume.

A repeat using Docker's `on-failure:5` policy recorded one automatic restart after the fence. From the start of ballast removal, the Server reached readiness and returned the same acknowledged body and revision in 0.348 seconds.
