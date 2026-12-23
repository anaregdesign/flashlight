import Std

namespace Flashlight.WorkerScheduling

inductive Workloads where
  | ttl | projection | both
  deriving DecidableEq, Repr

def parseWorkloads : String → Option Workloads
  | "ttl" => some .ttl
  | "projection" => some .projection
  | "ttl,projection" | "projection,ttl" => some .both
  | _ => none

def selectedByDefault (value : Option String) : Option Workloads :=
  match value with
  | none => some .projection
  | some raw => parseWorkloads raw

theorem omitted_workloads_default_to_projection :
    selectedByDefault none = some .projection := by
  rfl

theorem workload_selection_exact :
    parseWorkloads "ttl" = some .ttl ∧
      parseWorkloads "projection" = some .projection ∧
      parseWorkloads "ttl,projection" = some .both ∧
      parseWorkloads "projection,ttl" = some .both := by
  simp [parseWorkloads]

theorem invalid_workloads_rejected :
    parseWorkloads "" = none ∧ parseWorkloads "ttl," = none ∧
      parseWorkloads ",ttl" = none ∧ parseWorkloads "ttl,ttl" = none ∧
      parseWorkloads "projection,projection" = none ∧
      parseWorkloads "unknown" = none := by
  simp [parseWorkloads]

structure Config where
  ttl : Bool
  projection : Bool
  ttlCollections : Nat
  namespaces : Nat
  asyncFeed : Bool
  managed : Bool
  serving : Bool
  publisher : Bool
  feedback : Bool
  deriving DecidableEq, Repr

def selected (c : Config) : Bool := c.ttl || c.projection

def Valid (c : Config) : Prop :=
  (c.projection = true → c.asyncFeed = true ∧ 0 < c.namespaces) ∧
    (c.managed = true → c.projection = true) ∧
    (c.publisher = true → c.serving = true ∧ selected c = true)

def ttlTasks (c : Config) : Nat :=
  if c.ttl && decide (0 < c.ttlCollections) then 1 else 0

def staticTasks (c : Config) : Nat :=
  if c.projection && !c.managed then c.namespaces else 0

def managedTasks (c : Config) : Nat :=
  if c.projection && c.managed then 5 else 0

def publisherTasks (c : Config) : Nat :=
  if c.serving && c.publisher && selected c then 1 else 0

def feedbackTasks (c : Config) : Nat :=
  if c.projection && c.feedback then 1 else 0

def taskCount (c : Config) : Nat :=
  ttlTasks c + staticTasks c + managedTasks c + publisherTasks c + feedbackTasks c

inductive Phase where
  | setup | registered | running | joined
  deriving DecidableEq, Repr

def autonomousTasks (c : Config) : Phase → Nat
  | .running => taskCount c
  | _ => 0

theorem rpc_only_no_tasks (c : Config) (none : c.ttl = false ∧ c.projection = false) :
    taskCount c = 0 := by
  obtain ⟨ttl, projection⟩ := none
  simp [taskCount, ttlTasks, staticTasks, managedTasks, publisherTasks,
    feedbackTasks, selected, ttl, projection]

theorem zero_collections_no_ttl_task (c : Config) (empty : c.ttlCollections = 0) :
    ttlTasks c = 0 := by
  simp [ttlTasks, empty]

theorem enrolled_ttl_is_one_serial_task (c : Config)
    (selected : c.ttl = true) (enrolled : 0 < c.ttlCollections) :
    ttlTasks c = 1 := by
  simp [ttlTasks, selected, enrolled]

theorem projection_requires_async_feed (c : Config) (valid : Valid c)
    (selected : c.projection = true) :
    c.asyncFeed = true ∧ 0 < c.namespaces := by
  exact valid.1 selected

theorem publisher_requires_serving_and_work (c : Config)
    (enabled : c.publisher = true) (valid : Valid c) :
    c.serving = true ∧ selected c = true := by
  exact valid.2.2 enabled

theorem no_autonomous_work_before_or_after_pool (c : Config) (phase : Phase)
    (notRunning : phase ≠ .running) :
    autonomousTasks c phase = 0 := by
  cases phase <;> simp [autonomousTasks] at *

def refreshRequested (waiting : Bool) (ageMs : Nat) : Bool :=
  waiting && decide (1000 ≤ ageMs)

def refreshReads (waiting : Bool) (ageMs : Nat) : Nat :=
  if refreshRequested waiting ageMs then 1 else 0

theorem no_idle_feedback_reads (ageMs : Nat) :
    refreshReads false ageMs = 0 := by
  simp [refreshReads, refreshRequested]

theorem one_demand_coalesces (waiting : Bool) (ageMs : Nat) :
    refreshReads waiting ageMs ≤ 1 := by
  cases waiting <;> simp [refreshReads, refreshRequested] <;> split <;> omega

theorem feedback_refresh_requires_stale_demand (waiting : Bool) (ageMs : Nat)
    (read : refreshReads waiting ageMs = 1) :
    waiting = true ∧ 1000 ≤ ageMs := by
  simp [refreshReads, refreshRequested] at read
  exact read

def ttlFirst (startMs : Nat) := startMs + 1000
def ttlNext (completedMs : Nat) := completedMs + 1000
def ttlMayRun (nowMs dueMs : Nat) := decide (dueMs ≤ nowMs)

theorem ttl_first_delay (startMs : Nat) : startMs < ttlFirst startMs := by
  simp [ttlFirst]

theorem ttl_wake_cannot_run_early (nowMs dueMs : Nat) (early : nowMs < dueMs) :
    ttlMayRun nowMs dueMs = false := by
  simp [ttlMayRun, Nat.not_le.mpr early]

theorem ttl_next_delay_after_completion (completedMs : Nat) :
    completedMs < ttlNext completedMs := by
  simp [ttlNext]

def emptyDelay (emptyReads : Nat) : Nat :=
  match emptyReads with
  | 0 => 100
  | 1 => 200
  | 2 => 400
  | _ => 500

theorem empty_backoff_sequence :
    emptyDelay 0 = 100 ∧ emptyDelay 1 = 200 ∧
      emptyDelay 2 = 400 ∧ emptyDelay 3 = 500 ∧ emptyDelay 10 = 500 := by
  decide

structure Cost where
  workers : Nat
  controls : Nat
  streams : Nat
  receivers : Nat
  bytes : Nat
  deriving DecidableEq, Repr

def MiB := 1048576
def KiB := 1024

def ttlCost : Cost := ⟨1, 0, 0, 0, 17 * MiB⟩
def staticCost (batchKeys : Nat) : Cost :=
  ⟨0, 1, 1, 0, (4 + batchKeys) * MiB + 256 * KiB⟩
def managedReceiverCost : Cost := ⟨0, 0, 0, 1, 2 * MiB⟩
def managedLaneCost (batchKeys : Nat) : Cost :=
  ⟨0, 1, 0, 0, (4 + batchKeys) * MiB⟩
def controlCost : Cost := ⟨0, 1, 0, 0, MiB⟩

theorem ttl_cost_vector :
    ttlCost = ⟨1, 0, 0, 0, 17 * 1048576⟩ := by decide

theorem static_cost_vector (batchKeys : Nat) :
    staticCost batchKeys =
      ⟨0, 1, 1, 0, (4 + batchKeys) * 1048576 + 256 * 1024⟩ := by
  rfl

theorem managed_cost_vectors (batchKeys : Nat) :
    managedReceiverCost = ⟨0, 0, 0, 1, 2 * 1048576⟩ ∧
      managedLaneCost batchKeys = ⟨0, 1, 0, 0, (4 + batchKeys) * 1048576⟩ := by
  constructor <;> rfl

theorem bounded_control_cost :
    controlCost = ⟨0, 1, 0, 0, 1048576⟩ := by
  decide

-- Abstract batch progress; storage effects and assignment observations are
-- modeled separately by the projection and pipeline contracts.
def batchKeys (done : List Nat) (pending : List (List Nat)) : List Nat :=
  done ++ pending.flatten

theorem completed_batch_preserves_keys (done batch : List Nat) (pending : List (List Nat)) :
    batchKeys done (batch :: pending) = batchKeys (done ++ batch) pending := by
  simp [batchKeys, List.append_assoc]

theorem subdivided_batch_preserves_keys
    (done left right : List Nat) (pending : List (List Nat)) :
    batchKeys done ((left ++ right) :: pending) = batchKeys done (left :: right :: pending) := by
  simp [batchKeys, List.append_assoc]

def batchesMayAck (pending : List (List Nat)) : Bool := pending.isEmpty

theorem pending_batch_blocks_ack (batch : List Nat) (pending : List (List Nat)) :
    batchesMayAck (batch :: pending) = false := by
  rfl

end Flashlight.WorkerScheduling
