# Resumable projection rebuild

[Issue #113](https://github.com/anaregdesign/flashlight/issues/113) adds a bounded
repair sweep to [asynchronous projections](projection-engine.md). Keep source
writes and projection workers stopped throughout a repair, including pauses
between attempts. Use the same Keyspace, manifest and cluster for the entire
sweep. Run at most one rebuild on that namespace. A rebuild needs internally
consistent shadows, covers and counts and retained deletion markers.

A pass orders the asynchronously indexed collections by name, then scans
their primary keys in ascending byte order. Each page contains up to eight
records, including markers. Fresh reads and revision or absence guards on
primary records, shadows and affected counters still apply. Keep all effects
of one document in one transaction. A page can require multiple transactions
when the concrete plan exceeds Hitch's transaction limits.
The same [projection limits](configuration.md) govern each attempt.
For example, `FLASHLIGHT_PROJECTION_BATCH_KEYS=2` and
`FLASHLIGHT_PROJECTION_MIN_INTERVAL=5ms` divide a full page into at least
four guarded attempts with starts spaced by at least five milliseconds.
An attempt includes primary, shadow and counter reads and its guarded
Apply. The preceding scan reads up to eight records separately.

## Checkpoint rules

A checkpoint identifies the last primary key of a fully confirmed, nonempty
page. Publishing it on scan, or on the first completed subdivision of a page,
can skip uncommitted keys. For example, a page with keys A and B may need
two transactions. If B fails after A succeeds, resuming after B loses that
repair. Save the checkpoint only after both have confirmed. An ambiguous
Apply stops the command. Investigate before an explicit restart, which
must re-read current data and derive new guarded work. A rebuild never
acknowledges a change delivery or moves a Group cursor.

### What identifies a repair

The same namespace name and manifest can occur on both sides of a restore.
Even within one cluster incarnation a primary can change behind the
checkpoint when writes resume. Compare the exact Keyspace, manifest digest,
Hitch cluster incarnation and a fresh operator-supplied run ID on every
start. For a resumable pass, read the incarnation using the public Hitch SDK
`Inspect` on partition zero of `flashlight-projections`. Grant the rebuild
principal access to that Group. This inspection reads metadata and leaves
delivery state unchanged. Source quiescence and a stable route across calls
are operational preconditions. A run ID cannot detect intervening writes.

Persist the last completed document key, including its collection, in a
private checkpoint. Discard all Hitch scan tokens at process exit. Resume
in the same collection at the encoded last key followed by a zero byte
as an inclusive lower bound. This preserves IDs with the last ID as a
prefix. For example, resuming by incrementing the final byte of `a` to
`b` would skip `aa`. Continue with all later collections. Empty shard pages
may supply a continuation token without a record. Follow that token within
the current attempt without advancing the durable checkpoint.

## Run and resume

Set the [Hitch connection and namespace](configuration.md) settings. Start
`flashlight-rebuild` with neither a run ID nor a checkpoint path for a
one-shot sweep. For resumable work, choose a new run ID and an unused path
in an existing private directory on persistent storage.

```sh
export FLASHLIGHT_REBUILD_RUN_ID=orders-repair-7826
export FLASHLIGHT_REBUILD_CHECKPOINT_FILE=/var/lib/flashlight/repair-7826
flashlight-rebuild
```

On interruption, keep the namespace quiescent. Inspect any unknown commit
first. With the same environment and file, explicitly resume using

```sh
FLASHLIGHT_REBUILD_RESUME=true flashlight-rebuild
```

A fresh run refuses to overwrite an existing file. Resume requires both
settings and a valid private checkpoint. It also rejects malformed,
truncated or mismatched data. A completed checkpoint returns the completed
position without running another sweep. To start over use a new ID and
an unused path. Always start over after a restore, cutover, change to the
source, loss of the file or uncertainty about the maintenance window.

Do not log or share checkpoints. They contain a primary key. Protect both
the file and the directory from modification by other processes. A digest
detects accidental corruption. An operator able to rewrite the file can
also recompute the digest. Use a filesystem that supports private files,
hard links, atomic replacement and syncing both files and directories.
A partial in-place write could mix a new collection with an old key.
Instead, sync a private temporary file in the same directory and publish
it atomically. Create the initial file without replacement. On later writes
replace the previous checkpoint only after a whole page succeeds. A storage
error stops the run. If publication happened before the error, either
previous or newly published progress is safe for the same repair.

Progress counts confirmed nonempty pages and primary records across all
attempts, including deletion markers, without estimating a total. An empty
namespace can complete at zero pages. Check representative covers and counts
before resuming writes. For expired subscriptions and external effects use
[the gap recovery procedure](changes.md#recover-after-a-gap).

## Verification

[Rebuild.lean](../formal/Rebuild.lean) models each key as its rank in the
stable collection and primary-key order. It expands the final decision
of each guarded subdivision to its keys.

| Pass | Counterexample | Result and implementation obligation |
| --- | --- | --- |
| 1 | Saving scan position or counting successful keys skips unfinished work. | `complete_page`, `unknown_blocks_checkpoint` require every key confirmed and a page size in 1–8 before publishing its last key. |
| 2 | Restore can reuse a manifest. A writer can insert before the checkpoint. Incrementing the last byte skips prefix extensions. | `rejects_mismatch`, `exact_suffix` require a matched run and incarnation, a stationary key set and a strict key boundary. |
| 3 | Rewriting a file in place can preserve parts of two checkpoints. | `initial_safe`, `safe_step`, `failed_publish_preserves_position` preserve the confirmed prefix and untouched Group cursor across atomic publication and failures. `trace_safe` and `restart_from_confirmed_key` extend the result to arbitrary finite sequences of attempted pages. `complete_sweep` applies the projection convergence result. |

The proof assumes trustworthy checkpoint storage, complete ordered scans,
correct encoding and guards, and successful filesystem operations with the
stated atomicity. It does not prove operator behavior, continued availability,
request timing or the equivalence of Go and Lean. The projection invariants
still require [guarded batch reconciliation](projection-pipeline.md). A
partly completed page can leave extra coherent effects. A later attempt
reconciles the page afresh, including keys already at their final image.

The [Go tests](../sdks/go/direct/hitchstore/rebuild_test.go) interrupt and
resume a sweep across collections and prefix-related IDs, inject an unknown
decision into a split page, verify throttling, and reject corrupt files,
mismatched histories and malformed scan pages. The [live fixture](../scripts/check-hitch.sh)
exercises the checkpointed command, a completed resume on a read-only mount
and a fresh one-shot sweep in both Direct and Gateway modes.
