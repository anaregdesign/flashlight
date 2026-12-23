import Namespace
import Hosting
import Lean
import Authentication
import ServiceOperations
import Configuration
import Assignment
import ClientParity
import Flashlight
import DocumentTTL
import Governor
import Operations
import Pipeline
import Projection
import Rebuild
import Watch
import WorkerScheduling

open Lean Elab Command System

-- Discover sources independently of Lake's targets. The verifier and
-- differential runner are executed directly in CI, outside the model.
private partial def sources (dir : FilePath) (parent : Name) : IO (Array Name) := do
  let mut names := #[]
  for entry in ← dir.readDir do
    if ← entry.path.isDir then
      if entry.fileName != ".lake" then
        names := names ++ (← sources entry.path (.str parent entry.fileName))
    else if entry.path.extension == some "lean" then
      if let some stem := entry.path.fileStem then
        let moduleName := Name.str parent stem
        unless #[`Verify, `Differential].contains moduleName do
          names := names.push moduleName
  return names

run_cmd do
  let env ← getEnv
  let root := (FilePath.mk (← getFileName)).parent.getD "."
  let models ← liftIO (sources root .anonymous)
  let imported := env.allImportedModuleNames
  for m in models do
    unless imported.contains m do
      throwError "Unverified model source {m}"
  for required in #[`Flashlight.Naming.encode_exact, `Flashlight.Naming.distinct,
      `Flashlight.Naming.exact_bytes, `Flashlight.Naming.selected_iff,
      `Flashlight.Naming.ack_iff, `Hosting.access, `Hosting.settings, `Hosting.safe_trace, `Hosting.preserved,
      `Hosting.unary_available, `Hosting.watch_available, `Hosting.rejected, `Hosting.finish_watch,
      `Hosting.drain_blocks, `Hosting.cleanup, `Hosting.recovered,
      `Hosting.Worker.exclusive, `Hosting.Worker.start_iff, `Hosting.Worker.closed,
      `Hosting.Worker.at_most_once, `Hosting.Worker.access_iff, `Hosting.Worker.group_independent,
      `Flashlight.DocumentTTL.observe_iff, `Flashlight.DocumentTTL.plan_iff,
      `Flashlight.DocumentTTL.replacement_safe, `Flashlight.DocumentTTL.atomic_delete,
      `Flashlight.DocumentTTL.initial_consistent, `Flashlight.DocumentTTL.trace_consistent,
      `Flashlight.DocumentTTL.unknown_needs_reconciliation, `Flashlight.DocumentTTL.bounded,
      `Flashlight.DocumentTTL.work_bound, `Flashlight.DocumentTTL.first_pass,
      `Flashlight.DocumentTTL.progresses, `Flashlight.DocumentTTL.late_insertion,
      `Flashlight.DocumentTTL.Examples.boundary, `Flashlight.DocumentTTL.Examples.stale_replica,
      `Flashlight.DocumentTTL.Examples.deadline_alone_loses_recreation,
      `Flashlight.DocumentTTL.Examples.concurrent_collectors, `Flashlight.DocumentTTL.Examples.lost_reply,
      `Flashlight.nextTime_valid_and_fresh, `Flashlight.never_retry_unknown,
      `Flashlight.Projection.Operations.decision_exact, `Flashlight.Projection.Operations.reply_retry_iff,
      `Flashlight.Projection.Operations.malformed_reply_stops, `Flashlight.Watch.valid_key_lengths,
      `Flashlight.Watch.credit_exact, `Flashlight.Watch.checked_offer, `Flashlight.Watch.safe_trace,
      `Flashlight.Projection.Governor.interval_boundary, `Flashlight.Projection.Governor.conflict_retry_boundary,
      `Flashlight.Projection.Governor.limited_grant, `Flashlight.Projection.Governor.safe_trace,
      `Flashlight.Projection.Rebuild.unknown_blocks_checkpoint,
      `Flashlight.WorkerScheduling.omitted_workloads_default_to_projection,
      `Flashlight.WorkerScheduling.workload_selection_exact,
      `Flashlight.WorkerScheduling.invalid_workloads_rejected,
      `Flashlight.WorkerScheduling.rpc_only_no_tasks, `Flashlight.WorkerScheduling.zero_collections_no_ttl_task,
      `Flashlight.WorkerScheduling.enrolled_ttl_is_one_serial_task,
      `Flashlight.WorkerScheduling.projection_requires_async_feed,
      `Flashlight.WorkerScheduling.publisher_requires_serving_and_work,
      `Flashlight.WorkerScheduling.no_autonomous_work_before_or_after_pool,
      `Flashlight.WorkerScheduling.no_idle_feedback_reads,
      `Flashlight.WorkerScheduling.one_demand_coalesces,
      `Flashlight.WorkerScheduling.feedback_refresh_requires_stale_demand,
      `Flashlight.WorkerScheduling.ttl_first_delay,
      `Flashlight.WorkerScheduling.ttl_wake_cannot_run_early,
      `Flashlight.WorkerScheduling.ttl_next_delay_after_completion,
      `Flashlight.WorkerScheduling.empty_backoff_sequence,
      `Flashlight.WorkerScheduling.ttl_cost_vector,
      `Flashlight.WorkerScheduling.static_cost_vector,
      `Flashlight.WorkerScheduling.managed_cost_vectors,
      `Flashlight.WorkerScheduling.bounded_control_cost,
      `Flashlight.WorkerScheduling.completed_batch_preserves_keys,
      `Flashlight.WorkerScheduling.subdivided_batch_preserves_keys,
      `Flashlight.WorkerScheduling.pending_batch_blocks_ack] do
    unless (env.find? required).any (fun c => c.isTheorem) do
      throwError "Missing required theorem {required}"
  let allowed := #[`propext, `Classical.choice, `Quot.sound]
  let mut count : Nat := 0
  for (name, info) in env.constants.toList do
    if let some index := env.getModuleIdxFor? name then
      if models.contains imported[index.toNat]! then
        if let .axiomInfo _ := info then
          throwError "Unexpected axiom {name}"
        if let .thmInfo _ := info then
          for a in ← Lean.collectAxioms name do
            unless allowed.contains a do
              throwError "Unexpected axiom {a} in {name}"
          count := count + 1
  unless count > 0 do
    throwError "Empty proof audit"
  logInfo m!"Verified axiom dependencies for {count} theorem declarations in {models.size} models."

-- Pin the Document TTL decision independently of the model's predicates.
open Flashlight Flashlight.DocumentTTL in
example (index : DocumentTTL.Index) (before : DocumentTTL.Store) (a : Attempt) :
    (plan index before a).isSome = true ↔
      (a.hint.scope = a.current ∧ a.hint.key = a.key ∧ a.current.enabled = true ∧
        minTime ≤ a.hint.deadline ∧ a.hint.deadline ≤ maxTime ∧ a.hint.deadline ≤ a.now ∧
        a.now ≤ maxTime ∧
        ∃ doc, (before a.key).record = some (.live doc) ∧ doc.updated = a.hint.version ∧
          doc.body.selected = true ∧ doc.body.deadline = some a.hint.deadline) ∧
      a.matched ∧ a.size.fits := plan_iff index before a

open Flashlight Flashlight.DocumentTTL in
example (index : DocumentTTL.Index) (enabled : Nat → Bool) (before : DocumentTTL.Store)
    (a : Attempt) (ok : Allowed before a) (effect : Projection.tookEffect a.outcome) :
    (step index before a a.key).record = some (.marker a.hint.version) ∧
    (step index before a a.key).entries = [] ∧
    changes index enabled before a a.key = (if enabled a.key then [.delete] else []) ∧
    ∀ k, k ≠ a.key → step index before a k = before k ∧ changes index enabled before a k = [] :=
  (atomic_delete index enabled before a).1 ⟨ok, effect⟩
