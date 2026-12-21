import Namespace
import Hosting
import Lean
import Authentication
import ServiceOperations
import Configuration
import Assignment
import ClientParity
import Flashlight
import Governor
import Operations
import Pipeline
import Projection
import Rebuild
import Watch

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
      `Flashlight.nextTime_valid_and_fresh, `Flashlight.never_retry_unknown,
      `Flashlight.Projection.Operations.decision_exact, `Flashlight.Projection.Operations.reply_retry_iff,
      `Flashlight.Projection.Operations.malformed_reply_stops, `Flashlight.Watch.valid_key_lengths,
      `Flashlight.Watch.credit_exact, `Flashlight.Watch.checked_offer, `Flashlight.Watch.safe_trace,
      `Flashlight.Projection.Governor.interval_boundary, `Flashlight.Projection.Governor.conflict_retry_boundary,
      `Flashlight.Projection.Governor.limited_grant, `Flashlight.Projection.Governor.safe_trace,
      `Flashlight.Projection.Rebuild.unknown_blocks_checkpoint] do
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
