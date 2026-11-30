# Single-node operations

Keep one Server process attached to the database volume. Set `FLASHLIGHT_DATA_DIR` to the intended directory and run `flashlight-init` once under an existing parent directory. Start `flashlight` on the initialized or restored database. Reuse the data path on restarts and when replacing the container with the same release. [Docker quick start](../README.md#quick-start-with-docker)

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Database and backup formats, recovery tools, and configuration can change. Use the release that wrote the data when recovering it. Plan any transfer to a new release as a separate operation.

## Supervised recovery

Use `GET /readyz` for traffic admission and `GET /livez` for process liveness. A successful probe returns HTTP 204. A Server that is starting, fenced, or draining is unready. The Server checks storage health in the background, including while idle, and fences an unhealthy handle. A fence initiates a drain and results in a nonzero process exit. Configure a supervisor to restart it on the same volume. In Docker, use a policy such as `--restart on-failure:5` and alert on repeated restarts or a stopped container. Inspect persistent startup failures, including a missing database or a volume still held by another process. [Docker restart policy](https://docs.docker.com/engine/containers/start-containers-automatically/)

After reconnecting a volume or restarting a Server for recovery, use `flashlight-probe` with a dedicated client certificate when mutual TLS is configured. Wait for `/readyz`, then make a bounded `Get` of a known deployment document and confirm its fields and expected update time. Record time from termination through drain, directory lease release, reopen, and the successful validation read. Set the supervisor's stop grace period to cover HTTP drain and storage close on the target volume. [mTLS probes and credential rotation](mutual-tls.md)

See the [configuration reference](configuration.md) for HTTP timeouts, request admission, and shutdown settings. Use `flashlight_rpc_admission_rejections_total`, RPC in-flight and duration, and storage lock wait to distinguish admission pressure from a storage commit failure. When an `Apply` response is lost after the write started, reconcile with `Get` before any retry.

## Scheduled off-host backup

Schedule `StartBackup` from an operator identity during a quiet window based on the deployment's recovery point objective (RPO). For example, run one backup every night at 02:00 UTC. The Server remains available while the job runs. The worst recoverable data age includes the schedule interval and the delay until the next successful verification.

Use a dedicated archive filesystem backed by storage independent of the database host. Select a filesystem that supports Tarp's directory publication and sync semantics. A separate volume on the same host provides an isolation boundary for a drill, but it shares that host's failure domain. If the archive service uses object storage, stage and publish an immutable generation, then verify the downloaded image before recording it as recoverable. [Tarp backup and restore requirements](https://github.com/anaregdesign/tarp/blob/v0.17.0/docs/durability.md#L355-L392)

Use one deterministic `requestId` per scheduled occurrence. Poll `GetOperation` until the job succeeds, fails, or is interrupted. On a lost response, repeat admission with the same ID and operator identity. When a job succeeds, record the backup ID, committed sequence, verification time, and exact Server image tag or digest. Only advance the verified recovery point when the archive image is independently accessible. If publication is uncertain, inspect and verify the candidate generation before marking it recoverable. [Admin RPC examples](admin.md#inspect-the-service-and-run-maintenance)

Keep verified generations immutable and restrict archive access to recovery operators. Define retention against the RPO and delayed detection of accidental deletion or corruption. For example, retain 14 daily verified generations and verify a selected generation through a restore drill before removing older ones.

Have the scheduler publish the timestamps for the most recent recoverable generation as Unix seconds. Use `backup.verifiedAt` for verification and `backup.createdAt` as a conservative bound on the captured data age. The example uses the node_exporter textfile collector and allows two hours after a nightly job for verification and operator response. Substitute the actual instance label and set the cutoff limit to the deployment's RPO in seconds. A missing series also alerts. [node_exporter textfile collector](https://github.com/prometheus/node_exporter#textfile-collector) · [Prometheus alerting rules](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/)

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

Measure backup duration, foreground write p99, filesystem headroom, and delayed reclamation before settling on a schedule. Practice restore on separate infrastructure that can access the Admin archive independently of the source database. [Admin API backup and recovery](admin.md#retain-and-restore-a-backup)

## Restore drill and cutover

1. Choose a recorded verified generation. Start the recovery timer when the failure or drill begins. Record the generation's cutoff and sequence, and retrieve the matching released Server image. Preserve the source database and the archive.
2. From isolated recovery infrastructure, verify the archived image again and restore to a new volume through the same version of the container. The target path under the new volume must be absent and its parent must exist.

   ```sh
   generation=/srv/flashlight-admin/backups/RECORDED_BACKUP_ID
   docker volume create flashlight-restored
   docker run --rm --entrypoint /usr/local/bin/flashlight-verify-backup \
     --mount "type=bind,source=$generation,target=/archive,readonly" \
     --env FLASHLIGHT_BACKUP_DIR=/archive \
     "$image"
   docker run --rm --entrypoint /usr/local/bin/flashlight-restore \
     --mount type=volume,source=flashlight-restored,target=/data \
     --mount "type=bind,source=$generation,target=/archive,readonly" \
     --env FLASHLIGHT_BACKUP_DIR=/archive \
     "$image"
   ```

3. Start a Server using the new volume with traffic disabled. Wait for readiness and compare known document fields and update times against the expected backup cut. Check a representative `List` or `Query` after enabling secondary indexes. Confirm that post-cut changes are absent in a drill.
4. Keep client traffic paused until the old Server is stopped and the restored database is validated. Reconcile or invalidate application state newer than the cutoff, then switch clients to the restored Server. Discard cached update times, page tokens, and unresolved `Apply` attempts as described in the recovery contract.
5. Record time spent retrieving and restoring the generation, time until validated service, and the recoverable data age at failure. Compare service time with the recovery time objective (RTO) and data age with the RPO. Run drills after material changes in image version, data size, or storage path.

## Disk pressure

Scrape `node_filesystem_avail_bytes` for the filesystem that contains the database. It measures space available to non-root processes. Resolve the Docker volume to its host storage and check the target mount and exporter filters. Alert on a missing series for that mount. If storage enforces a lower quota than the filesystem capacity, monitor the quota as well. Observe `tarp_selected_data_bytes`, pending reclaim, pinned retired DATA, the engine's advisory `tarp_compaction_write_reserve_bytes`, compaction errors, capacity write errors, and commit latency and outcome together. [node_exporter filesystem collector](https://github.com/prometheus/node_exporter/blob/master/collector/filesystem_common.go)

Set the critical threshold to leave the larger of the engine write reserve plus the largest admitted write and the measured staging budget for the chosen recovery action. Leave headroom for foreground growth during backup, compaction, or index builds. For full compaction, budget for live DATA, parity, index and metadata. Set the warning higher by the measured peak net disk growth multiplied by the scrape, alert hold, and operator response time. Recalibrate after deploying secondary indexes or a change in write patterns.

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

When the warning fires, reduce write or maintenance pressure, confirm the actual mount and quota, then add space or remove only operator-owned content outside the database. Never delete physical database files to recover headroom. Request full compaction only after providing staging space and preserving a verified backup. Return traffic after the intended database reopens and known acknowledged writes are readable.

Repeat the drill on a disposable, bounded volume in the target container environment. Seed acknowledged documents and save their update times, then use a two-document `Apply` workload at the measured peak until the warning fires and writes fail. Record available bytes and commit outcomes as the workload crosses each threshold. Optionally add removable ballast outside the database directory to test filesystem exhaustion after crossing the alert threshold. Restore free space, restart with the same volume, and verify the typed document fields and timestamps plus the all-or-none state of each interrupted batch. Repeat with active secondary indexes to measure write amplification and verify `Query` after reopen.

## Local validation

In v0.3.0, two 64 MiB tmpfs drills each committed 130 batches of two documents of approximately 220 KiB. One used a compound secondary index. Prometheus rule replay with the observed available bytes, a 24 MiB warning, and a 500 ms hold fired at 6.750 seconds. Writes failed at 10.761 seconds without the index and 10.818 seconds with it. Both recorded a `filesystem_full` capacity error and a `not_applied` commit. A read at exhaustion triggered the fence and the Server exited. Removing an 8 MiB ballast file restored headroom. The Server reopened the same volume, preserved acknowledged JSON bodies and revisions, and showed neither failed document or its index entry until the batch was retried. This measured application recovery on a disposable volume.

A repeat using Docker's `on-failure:5` policy recorded one automatic restart after the fence. From the start of ballast removal, the Server reached readiness and returned the same acknowledged body and revision in 0.348 seconds.
