namespace Flashlight.Watch

/-!
An offset is exclusive. Worker progress means a whole event's effect is
durable or the event repeats a key already reconciled in this same batch.
Three rejected designs fail with one partition and one worker.
-/

-- Validate decoded document key components by UTF-8 byte, including
-- every key in a multi-event delivery before invoking the first handler.
def nameByte (b : UInt8) : Bool :=
  (65 ≤ b && b ≤ 90) || (97 ≤ b && b ≤ 122) || (48 ≤ b && b ≤ 57) ||
    b == 46 || b == 95 || b == 126 || b == 45

def nameFits (name : String) (limit : Nat) : Bool :=
  let bytes := name.toUTF8.data
  0 < bytes.size && bytes.size ≤ limit && bytes.all nameByte

def validKey (collection id : String) : Bool := nameFits collection 64 && nameFits id 256

theorem valid_key_lengths {collection id : String} (ok : validKey collection id = true) :
    0 < collection.toUTF8.size ∧ collection.toUTF8.size ≤ 64 ∧
    0 < id.toUTF8.size ∧ id.toUTF8.size ≤ 256 := by
  simp only [validKey, nameFits, Bool.and_eq_true, decide_eq_true_eq] at ok
  exact ⟨ok.1.1.1, ok.1.1.2, ok.2.1.1, ok.2.1.2⟩

-- Hitch charges the sum of encoded event sizes, excluding the envelope.
def validCredit (sizes : List Nat) (declared limit : Nat) : Bool :=
  sizes.sum == declared && declared ≤ limit

theorem credit_exact {sizes : List Nat} {declared limit : Nat}
    (ok : validCredit sizes declared limit = true) :
    sizes.sum = declared ∧ sizes.sum ≤ limit := by
  simp [validCredit] at ok
  exact ⟨ok.1, ok.1 ▸ ok.2⟩

-- Committing a send or a partial handler result loses the unprocessed suffix.
theorem send_is_not_progress :
    let processed := 1
    let nextAfterCrash := 2
    ¬ nextAfterCrash ≤ processed := by decide

-- Reusing a range as the ACK identity admits a former owner's late ACK.
theorem range_is_not_a_token :
    let rangeOnly := fun (a b : Nat × Nat) => a.1 = b.1
    rangeOnly (7, 1) (7, 2) ∧ (7, 1) ≠ ((7, 2) : Nat × Nat) := by decide

-- One more event can join a new owner's delivery after an expired lease.
theorem same_cursor_can_regroup (next : Nat) :
    (next, next + 1) ≠ (next, next + 2) := by simp

-- With one shared slot even the ACK needed by that watch cannot run.
theorem shared_pool_starves_ack :
    let available := fun (used limit : Nat) => used < limit
    ¬ available 1 1 ∧ available 0 1 := by decide

/-- One Group and partition. The token abstracts an unforgeable binding of
scope, assignment generation and the current nonempty range. The processed
frontier is ghost state, independent of the consumer's volatile progress. -/
structure State where
  next : Nat
  processed : Nat
  generation : Nat
  count : Nat
  bytes : Nat
  done : Nat

def initial (start : Nat) : State :=
  ⟨start, start, 0, 0, 0, 0⟩

def Safe (s : State) : Prop :=
  s.next + s.done ≤ s.processed ∧ s.done ≤ s.count ∧ s.count ≤ 32 ∧
  s.bytes ≤ 128 * 1024

def ready (s : State) (token : Nat × Nat) : Prop :=
  token = (s.generation, s.next) ∧ s.count > 0 ∧ s.done = s.count

inductive Step : State → State → Prop where
  | offer (s : State) (n size : Nat) (free : s.count = 0)
      (positive : n > 0) (events : n ≤ 32) (credit : size ≤ 128 * 1024) :
      Step s { s with count := n, bytes := size }
  | handled (s : State) (pending : s.done < s.count) :
      Step s { s with done := s.done + 1, processed := max s.processed (s.next + s.done + 1) }
  | ack (s : State) (token : Nat × Nat) (complete : ready s token) :
      Step s { s with next := s.next + s.count, count := 0, bytes := 0, done := 0 }
  | reconnect (s : State) : Step s { s with done := 0 }
  | reassign (s : State) : Step s { s with done := 0, generation := s.generation + 1, count := 0, bytes := 0 }
  -- Empty readiness and idle heartbeats, duplicate ACK, gap, failed send
  -- or failed processing can never move the durable Group frontier.
  | unchanged (s : State) : Step s s

theorem checked_offer (s : State) (sizes : List Nat) (declared : Nat)
    (free : s.count = 0) (positive : sizes.length > 0) (events : sizes.length ≤ 32)
    (credit : validCredit sizes declared (128 * 1024) = true) :
    Step s {s with count := sizes.length, bytes := sizes.sum} :=
  .offer s _ _ free positive events (credit_exact credit).2

theorem initial_safe (start : Nat) : Safe (initial start) := by
  simp [initial, Safe]

theorem safe_step {s t : State} (safe : Safe s) (step : Step s t) :
    Safe t ∧ s.next ≤ t.next ∧ s.processed ≤ t.processed := by
  cases step <;> simp_all [Safe, ready] <;> omega

inductive Trace (s : State) : State → Prop where
  | refl : Trace s s
  | tail {u v : State} (prior : Trace s u) (step : Step u v) : Trace s v

theorem safe_trace {s t : State} (safe : Safe s)
    (trace : Trace s t) : Safe t := by
  induction trace with
  | refl => exact safe
  | tail _ step ih => exact (safe_step ih step).1

theorem only_finished_ack_advances {s t : State} (step : Step s t) (advanced : s.next < t.next) :
    s.count > 0 ∧ s.done = s.count ∧ t.next = s.next + s.count ∧ t.count = 0 := by
  cases step <;> simp_all [ready]

theorem outstanding_is_stable {s t : State} (step : Step s t)
    (pending : s.count > 0) (same : s.next = t.next) (lease : s.generation = t.generation) :
    t.count = s.count ∧ t.bytes = s.bytes := by
  cases step <;> first | exact ⟨rfl, rfl⟩ | simp at same lease <;> omega

theorem reassignment_preserves_cursor {s t : State} (step : Step s t)
    (newOwner : s.generation ≠ t.generation) :
    t.next = s.next ∧ t.done = 0 ∧ t.count = 0 := by
  cases step <;> simp_all

theorem old_token_fenced (s : State) :
    ¬ ready {s with generation := s.generation + 1} (s.generation, s.next) := by
  simp [ready]

-- Progress bound for one successful pass after reconnection. This is
-- conditional on the lease, transport, and every reconciliation succeeding.
theorem finished_can_ack (s : State) (outstanding : s.count > 0)
    (finished : s.done = s.count) :
    ∃ t, Step s t ∧ t.next = s.next + s.count ∧ t.count = 0 :=
  ⟨_, .ack s _ ⟨rfl, outstanding, finished⟩, rfl, rfl⟩

theorem redelivery_can_finish (remaining : Nat) (s : State)
    (pending : s.count > 0) (work : s.done + remaining = s.count) :
    ∃ t, Trace s t ∧ t.next = s.next + s.count ∧ t.count = 0 := by
  induction remaining generalizing s with
  | zero =>
    obtain ⟨t, step, advanced⟩ := finished_can_ack s pending (by omega)
    exact ⟨t, .tail .refl step, advanced⟩
  | succ n ih =>
    have handled := Step.handled s (by omega)
    obtain ⟨t, trace, advanced⟩ := ih {s with done := s.done + 1, processed := max s.processed (s.next + s.done + 1)} pending (show s.done + 1 + n = s.count by omega)
    refine ⟨t, ?_, advanced⟩
    clear advanced
    induction trace with
    | refl => exact .tail .refl handled
    | tail _ step prior => exact .tail prior step

def admit (limit unary streams : Nat) : Prop := unary < limit ∧ streams ≤ limit

theorem separate_admission (limit unary streams : Nat) (slot : unary < limit)
    (bounded : streams ≤ limit) : admit limit unary streams ∧ unary + streams < 2 * limit := by
  unfold admit
  omega

end Flashlight.Watch
