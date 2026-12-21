import Std

namespace Flashlight.Projection.Governor

/-!
# Admission for projection attempts

Each process has immutable hard limits. One transition admits one attempt,
including a retry or a child of a locally oversized plan. Times are integer
ticks. Admission and completion are serialized, RPC execution is concurrent.
-/

structure Config where
  concurrency : Nat
  batchKeys : Nat
  workMiB : Nat
  interval : Nat

def charge (c : Config) := 4 + c.batchKeys
def capacity (c : Config) := min c.concurrency (c.workMiB / charge c)

def CapacityValid (c : Config) : Prop :=
  1 ≤ c.concurrency ∧ c.concurrency ≤ 4 ∧ 1 ≤ c.batchKeys ∧ c.batchKeys ≤ 16 ∧
    charge c ≤ c.workMiB ∧ c.workMiB ≤ 80

-- Startup checks the pacing bound as well as the hard resource bounds.
def Valid (c : Config) : Prop := CapacityValid c ∧ c.interval ≤ 1000000000

instance (c : Config) : Decidable (CapacityValid c) := by
  unfold CapacityValid
  infer_instance

instance (c : Config) : Decidable (Valid c) := by
  unfold Valid
  infer_instance

theorem interval_boundary :
    Valid ⟨1,1,5,1000000000⟩ ∧ ¬Valid ⟨1,1,5,1000000001⟩ := by decide

-- Separate gates each satisfy the cap but exceed the process budget.
theorem independent_gates_overbook :
    let c : Config := ⟨4, 16, 80, 0⟩
    let active := capacity c
    active * charge c ≤ c.workMiB ∧ (active + active) * charge c > c.workMiB := by
  decide

-- Decreasing just the batch size does not bound the number of admissions.
theorem key_limit_alone_insufficient :
    let c : Config := ⟨4, 1, 10, 0⟩
    capacity c = 2 ∧ c.concurrency * charge c > c.workMiB := by
  decide

-- With one slot, a parent retaining it while awaiting either child cannot proceed.
theorem recursive_hold_blocks_split :
    let c : Config := ⟨4, 16, 20, 0⟩
    capacity c = 1 ∧ ¬ 1 < capacity c ∧ 0 < capacity c := by
  decide

theorem capacity_bounds {c : Config} (valid : CapacityValid c) :
    1 ≤ capacity c ∧ capacity c ≤ 4 ∧ capacity c * charge c ≤ c.workMiB := by
  obtain ⟨pos, upper, _, _, fits, _⟩ := valid
  have cost : 0 < charge c := by unfold charge; omega
  have available : 1 ≤ c.workMiB / charge c :=
    (Nat.le_div_iff_mul_le cost).mpr (by simpa using fits)
  unfold capacity
  exact ⟨Nat.le_min.mpr ⟨pos, available⟩, Nat.le_trans (Nat.min_le_left ..) upper,
    (Nat.le_div_iff_mul_le cost).mp (Nat.min_le_right ..)⟩

-- Two full record images and 16 covering keys with 16 corresponding counter
-- keys per document. One copy of each encoded key is counted.
theorem estimated_images (keys : Nat) :
    keys * (2 * 262528 + 32 * 8587) ≤ keys * 1048576 := by omega

/-!
## Refinement 1: pacing belongs to starts

A concurrency cap allows an arbitrary burst when operations return quickly.
Even a correctly paced outer loop is insufficient if a guard conflict can
start a new attempt without admission.
-/

def Spaced (last : Option Nat) (now interval : Nat) : Prop :=
  match last with
  | none => True
  | some t => t + interval ≤ now

theorem unmetered_retry :
    Spaced none 100 10 ∧ ¬ Spaced (some 100) 101 10 := by
  simp [Spaced]

-- A new limit is an admission ceiling. It cannot revoke earlier permits.
theorem shrinking_cannot_preempt :
    let running := 4
    let reduced := 1
    running > reduced ∧ ¬ running < reduced ∧ ¬ running - 1 < reduced := by
  decide

structure State where
  running : Nat
  last : Option Nat
  cooldown : Nat

def limit (c : Config) (slow : Bool) :=
  if slow then 1 else capacity c

def spacing (c : Config) (slow : Bool) :=
  if slow then max c.interval 10000000 else c.interval

def Admit (c : Config) (s : State) (slow : Bool) (now keys : Nat) : Prop :=
  1 ≤ keys ∧ keys ≤ c.batchKeys ∧ s.running < limit c slow ∧
    Spaced s.last now (spacing c slow)

def start (s : State) (now : Nat) : State :=
  { s with running := s.running + 1, last := some now }

def finish (s : State) (conflict : Bool) (now : Nat) : State :=
  { s with
    running := s.running - 1
    cooldown := if conflict then now + 1000000000 else s.cooldown }

theorem starts_spaced {c : Config} {s : State} {slow : Bool} {now keys prev : Nat}
    (ok : Admit c s slow now keys) (last : s.last = some prev) :
    prev + c.interval ≤ now := by
  have pace := ok.2.2.2
  rw [last] at pace
  cases slow <;> simp [Spaced, spacing] at pace <;> omega

theorem drain_first {c : Config} {s : State} {now keys : Nat} (busy : 0 < s.running) :
    ¬ Admit c s true now keys := by
  intro ok
  have := ok.2.2.1
  simp [limit] at this
  omega

theorem retry_rechecks_time (s : State) (t : Nat) (conflict : Bool) (done : Nat)
    {c : Config} {slow : Bool} {now keys : Nat}
    (ok : Admit c (finish (start s t) conflict done) slow now keys) :
    t + c.interval ≤ now :=
  starts_spaced ok rfl

/-!
## Refinement 2: reduce capacity using live signals

Concurrency and rate remain bounded even with arbitrary signal changes.
A healthy sample must still be fresh at the actual admission. Wall time
(unix milliseconds) and local monotonic scheduling (nanoseconds) are separate.
Malformed and unavailable inputs map to invalid. Disabled is explicit.
-/

inductive Signal
  | disabled
  | invalid
  | reading (unixMs p95Us : Nat)

def fast (signal : Signal) (wallMs budgetUs : Nat) : Bool :=
  match signal with
  | .disabled => true
  | .invalid => false
  | .reading stamp latency =>
    decide (0 < stamp ∧ stamp ≤ wallMs ∧ wallMs ≤ stamp + 30000 ∧
      0 < latency ∧ latency ≤ budgetUs)

def reduce (s : State) (now : Nat) (signal : Signal) (wallMs budgetUs : Nat) : Bool :=
  decide (now < s.cooldown) || !fast signal wallMs budgetUs

-- Measuring only age using saturating subtraction accepts future samples.
theorem future_is_not_fresh :
    (100 : Nat) - 500 ≤ 30000 ∧ fast (.reading 500 1) 100 50 = false := by decide

-- A sample checked only by a poller can expire while a permit is queued.
theorem expiry_in_queue :
    fast (.reading 5 1) 30005 1 = true ∧ fast (.reading 5 1) 30006 1 = false := by decide

theorem fast_requires_recent {stamp latency wallMs budgetUs : Nat}
    (ok : fast (.reading stamp latency) wallMs budgetUs = true) :
    stamp ≤ wallMs ∧ wallMs ≤ stamp + 30000 ∧ 0 < latency ∧ latency ≤ budgetUs := by
  simp only [fast, decide_eq_true_eq] at ok
  exact ok.2

theorem conflict_slows (s : State) {t now : Nat} (signal : Signal) (wallMs budgetUs : Nat)
    (during : now < t + 1000000000) :
    reduce (finish s true t) now signal wallMs budgetUs = true := by
  simp [reduce, finish, during]

theorem stale_or_slow (s : State) (now : Nat) {signal : Signal} {wallMs budgetUs : Nat}
    (bad : fast signal wallMs budgetUs = false) :
    reduce s now signal wallMs budgetUs = true := by
  simp [reduce, bad]

theorem healthy_recovers (s : State) {now : Nat} {signal : Signal} {wallMs budgetUs : Nat}
    (clear : s.cooldown ≤ now) (ok : fast signal wallMs budgetUs = true) :
    reduce s now signal wallMs budgetUs = false := by
  simp [reduce, ok, Nat.not_lt.mpr clear]

-- A missing signal still allows a correctly spaced start from idle.
theorem reduced_progress {c : Config} {s : State} {now keys : Nat}
    (idle : s.running = 0) (size : 1 ≤ keys ∧ keys ≤ c.batchKeys)
    (ready : Spaced s.last now (max c.interval 10000000)) :
    Admit c s true now keys := by
  exact ⟨size.1, size.2, by simp [idle, limit], ready⟩

-- The gate derives its policy again for every admission, including retries.
def Admitted (c : Config) (s : State) (now keys : Nat) (signal : Signal)
    (wallMs budgetUs : Nat) : Prop :=
  Admit c s (reduce s now signal wallMs budgetUs) now keys

theorem limited_grant {c : Config} {s : State} {now keys wallMs budgetUs : Nat} {signal : Signal}
    (grant : Admitted c s now keys signal wallMs budgetUs)
    (limited : now < s.cooldown ∨ fast signal wallMs budgetUs = false) :
    (start s now).running = 1 ∧ Spaced s.last now (max c.interval 10000000) := by
  have slow : reduce s now signal wallMs budgetUs = true := by
    rcases limited with h | h <;> simp [reduce, h]
  unfold Admitted at grant
  rw [slow] at grant
  have idle := grant.2.2.1
  simp [limit] at idle
  exact ⟨by simp [start, idle], grant.2.2.2⟩

inductive Reachable (c : Config) : State → Prop
  | empty : Reachable c ⟨0, none, 0⟩
  | grant {s now keys signal wallMs budgetUs} : Reachable c s →
      Admitted c s now keys signal wallMs budgetUs →
      Reachable c (start s now)
  | release {s conflict now} : Reachable c s → 0 < s.running →
      Reachable c (finish s conflict now)

theorem safe_trace {c : Config} {s : State} (valid : Valid c) (trace : Reachable c s) :
    s.running ≤ capacity c ∧ s.running ≤ 4 ∧ s.running * charge c ≤ c.workMiB := by
  obtain ⟨pos, bound, fits⟩ := capacity_bounds valid.1
  have cap : s.running ≤ capacity c := by
    induction trace with
    | empty => exact Nat.zero_le _
    | grant _ ok _ =>
      have h := ok.2.2.1
      unfold limit at h
      simp only [start]
      split at h <;> omega
    | release _ _ ih => simp only [finish]; omega
  exact ⟨cap, Nat.le_trans cap bound, Nat.le_trans (Nat.mul_le_mul_right _ cap) fits⟩

theorem conflict_retry_boundary :
    let c : Config := ⟨4,16,80,0⟩
    let idle : State := ⟨0,none,0⟩
    let cool := finish (start idle 0) true 1
    Reachable c cool ∧ ¬Admitted c cool 2 1 .disabled 0 0 ∧
      Reachable c (start cool 10000000) := by
  intro c idle cool
  have first : Reachable c (start idle 0) :=
    .grant (keys := 1) (signal := .disabled) (wallMs := 0) (budgetUs := 0) .empty
      (by simp [Admitted, Admit, Spaced, limit, reduce, fast, capacity, charge, c, idle])
  have cooled : Reachable c cool := .release first (by decide)
  refine ⟨cooled, ?_, .grant (keys := 1) (signal := .disabled)
    (wallMs := 0) (budgetUs := 0) cooled ?_⟩ <;>
    simp [Admitted, Admit, Spaced, limit, reduce, fast, spacing, cool, finish, start, idle, c]

end Flashlight.Projection.Governor
