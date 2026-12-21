import Pipeline

namespace Flashlight.Projection.Operations
open Pipeline

/- A wave collects results from every started batch. Invalid input, policy or
corruption must dominate a concurrent transient failure. Cancellation can
stop further work but cannot hide an unknown commit. -/
inductive Verdict where
  | success | retry | cancelled | terminal | unknown
  deriving DecidableEq, Repr

open Verdict

def join : Verdict → Verdict → Verdict
  | unknown, _ | _, unknown => unknown
  | terminal, _ | _, terminal => terminal
  | cancelled, _ | _, cancelled => cancelled
  | retry, _ | _, retry => retry
  | _, _ => success

def combine (xs : List Verdict) := xs.foldr join success

-- Regression witnesses for two tempting implementations.
theorem retry_on_any_is_unsafe :
    retry ∈ [retry, terminal] ∧ combine [retry, terminal] = terminal := by decide

theorem first_failure_loses_uncertainty :
    [cancelled, unknown].head? = some cancelled ∧
      combine [cancelled, unknown] = unknown := by decide

theorem schedule_independent (x y z : Verdict) :
    join (join x y) z = join x (join y z) ∧ join x y = join y x := by
  cases x <;> cases y <;> cases z <;> decide

theorem only_success (xs : List Verdict) :
    combine xs = success ↔ ∀ x ∈ xs, x = success := by
  have h (a b : Verdict) : join a b = success ↔ a = success ∧ b = success := by
    cases a <;> cases b <;> decide
  induction xs with
  | nil => simp [combine]
  | cons x xs ih =>
    change join x (combine xs) = success ↔ _
    simp [h, ih]

theorem unknown_wins (xs : List Verdict) :
    combine xs = unknown ↔ unknown ∈ xs := by
  have h (a b : Verdict) : join a b = unknown ↔ a = unknown ∨ b = unknown := by
    cases a <;> cases b <;> decide
  induction xs with
  | nil => simp [combine]
  | cons x xs ih =>
    change join x (combine xs) = unknown ↔ _
    simp [h, ih, eq_comm]

theorem retry_safe (xs : List Verdict) (again : combine xs = retry) :
    ∀ x ∈ xs, x = success ∨ x = retry := by
  have step (a b : Verdict) (h : join a b = success ∨ join a b = retry) :
      (a = success ∨ a = retry) ∧ (b = success ∨ b = retry) := by
    cases a <;> cases b <;> simp_all [join]
  have ok : combine xs = success ∨ combine xs = retry := Or.inr again
  clear again
  induction xs with
  | nil => simp
  | cons a xs ih =>
    have parts := step a (combine xs) ok
    exact List.forall_mem_cons.mpr ⟨parts.1, ih parts.2⟩

-- Even a perfectly current Group can be behind the source.
structure Backlog where
  outbox : Nat
  next : Nat
  tail : Nat

def lag (b : Backlog) := b.tail - b.next

theorem invisible_source : ∃ b : Backlog, b.next ≤ b.tail ∧ lag b = 0 ∧ b.outbox > 0 :=
  ⟨⟨1, 0, 0⟩, by decide⟩

-- Reply order, duplicate observations and old stream frames cannot give
-- monitoring data any authority to advance the Group.
def approved (t : Ticket Key) (classify : Key → Verdict) : Prop :=
  streamKeys t.ranges ≠ [] ∧ combine ((streamKeys t.ranges).map classify) = success

def effect : Verdict → Outcome
  | success => .committed
  | _ => .unknown false

theorem approval_exact (t : Ticket Key) (v : Key → Verdict) :
    approved t v ↔ finished t (fun k => effect (v k)) := by
  have h (x : Verdict) : effect x = .committed ↔ x = success := by
    cases x <;> simp [effect]
  unfold approved finished
  rw [only_success, deduplicated_worker_ack]
  simp [h, List.length_pos_iff]

theorem can_ack (s : Window Key) (t : Ticket Key) (v : Key → Verdict)
    (current : currentTicket s t) (done : approved t v) :
    ∃ u, Trace s u ∧ u.next = t.stop ∧ s.pending = t.ranges ++ u.pending :=
  can_finish _ _ _ current ((approval_exact _ _).mp done)

theorem cancelled_or_unknown (t : Ticket Key) (v : Key → Verdict) (k : Key)
    (inside : k ∈ streamKeys t.ranges) (bad : v k ≠ success) : ¬approved t v := by
  intro a
  exact bad ((only_success _).mp a.2 _ (List.mem_map_of_mem inside))

-- The previous wave bounds are weakened only downwards, so one error
-- slot per chunk suffices even with a smaller key limit.
theorem chunk_bound (batch count : Nat) (positive : 1 ≤ batch)
    (small : batch ≤ 16) (credit : count ≤ 4 * batch) :
    count ≤ 64 ∧ (count + batch - 1) / batch ≤ 4 := by
  constructor
  · omega
  · rw [Nat.div_le_iff_le_mul_add_pred positive]
    omega

-- Backoff is capped before jitter. Delays below are in nanoseconds.
def delay (base sample : Nat) := base / 2 + sample
theorem jitter_bounded (base sample : Nat) (lo : 2 ≤ base) (hi : base ≤ 10000000000)
    (uniform : sample < base - base / 2) :
    0 < delay base sample ∧ delay base sample < base ∧
      2 ≤ min (base * 2) 10000000000 ∧ min (base * 2) 10000000000 ≤ 10000000000 := by
  unfold delay
  omega

-- A manager snapshot is a time-stamped observation. A later ACK from
-- a different call cannot be subtracted from that earlier tail.
theorem mixed_samples_invalid :
    let old : Backlog := ⟨0, 4, 6⟩
    let fresh : Backlog := ⟨0, 8, 9⟩
    old.next ≤ old.tail ∧ fresh.next ≤ fresh.tail ∧ old.tail < fresh.next := by decide

theorem measured_suffix (b : Backlog) (valid : b.next ≤ b.tail) :
    lag b + b.next = b.tail := Nat.sub_add_cancel valid

-- Bounded work alone does not establish completion within an ACK lease.
theorem throttled_lease :
    let starts := 64
    let intervalMillis := 1000
    (starts - 1) * intervalMillis > 30000 := by decide

-- Joint refinement: the reserved subscription's hard bounds remain
-- valid for every configured batch size, even in the slow state.
theorem reduced_wave (batch work : Nat) (positive : 1 ≤ batch) (small : batch ≤ 16)
    (credit : work ≤ 4 * batch) (interval : Nat) (cap : interval ≤ 1000) :
    work ≤ 64 ∧ (work + batch - 1) / batch ≤ 4 ∧
    ((work + batch - 1) / batch - 1) * max interval 10 ≤ 3000 := by
  obtain ⟨events, chunks⟩ := chunk_bound _ _ positive small credit
  exact ⟨events, chunks, Nat.mul_le_mul (show (work + batch - 1) / batch - 1 ≤ 3 by omega)
    (show max interval 10 ≤ 1000 by omega)⟩

-- The spacing component alone is small for a single wave. Multiple
-- owners on the same process can still exhaust the wall clock lease.
theorem shared_lease_counterexample :
    let partitions := 8
    let batches := 4
    (partitions * batches - 1) * 1000 > 30000 := by decide

-- A transient stream abort may precede a restore. Validating only each
-- individual reply would accept two different histories.
structure Frame where
  history : Nat
  expected : Nat
  start : Nat

def accept (p : Nat) (f : Frame) : Bool :=
  f.history == p && f.start == f.expected

theorem repin_counterexample :
    accept 1 ⟨1, 0, 0⟩ ∧ accept 2 ⟨2, 0, 0⟩ ∧ ¬accept 1 ⟨2, 0, 0⟩ := by decide

theorem fixed_history (p : Nat) (frames : List Frame)
    (h : frames.all (accept p)) :
    ∀ f ∈ frames, f.history = p ∧ f.start = f.expected := by
  simpa [accept, List.all_eq_true] using h

-- Check the shape of a reply against the original, immutable request.
inductive Reply where
  | applied (revision : Bool)
  | rejected (index : Nat)
  | absent

def decision (puts : Bool) (checks : Nat) : Reply → Verdict
  | .applied revision => if revision = puts then success else unknown
  | .rejected index => if index < checks then retry else unknown
  | .absent => unknown

theorem decision_exact (puts : Bool) (checks : Nat) (r : Reply) :
    (decision puts checks r = success ↔ r = .applied puts) ∧
    (decision puts checks r = retry ↔ ∃ i < checks, r = .rejected i) := by
  cases r <;> simp [decision] <;> split <;> simp_all

theorem malformed_not_actionable (checks : Nat) :
    decision true checks (.applied false) = unknown ∧
    decision false checks (.rejected checks) = unknown := by simp [decision]

-- Foreground Apply, manifest creation and projection use the same
-- physical request. A marker Put counts even for a logical Delete.
def replyOutcome (puts : Bool) (checks : Nat) (r : Reply) (didCommit : Bool) : Outcome :=
  match decision puts checks r with
  | .success => .committed
  | .retry => .notApplied
  | _ => .unknown didCommit

theorem reply_retry_iff (puts : Bool) (checks : Nat) (r : Reply) (didCommit : Bool) :
    canRetryAfter (replyOutcome puts checks r didCommit) = true ↔
      ∃ i < checks, r = .rejected i := by
  rw [← (decision_exact puts checks r).2]
  unfold replyOutcome
  cases decision puts checks r <;> simp [canRetryAfter]

theorem malformed_reply_stops (puts : Bool) (checks : Nat) (r : Reply) (didCommit : Bool)
    (invalid : decision puts checks r = .unknown) :
    replyOutcome puts checks r didCommit = .unknown didCommit ∧
      canRetryAfter (replyOutcome puts checks r didCommit) = false := by
  unfold replyOutcome
  rw [invalid]
  exact ⟨rfl, never_retry_unknown didCommit⟩

-- Waiting for the other lanes can make an already expired sample look new.
theorem stamp_at_receipt (receipt publish scrape ttl : Nat)
    (ordered : receipt ≤ publish) (stale : receipt + ttl < scrape) :
    scrape - publish ≤ scrape - receipt ∧ ttl < scrape - receipt := by omega

theorem late_publish : 0 + 30 < 40 ∧ ¬ (39 + 30 < 40) := by decide

-- Gateway validates a multi-shard BatchGet. The view can change while
-- a writer is active. ABORTED alone does not identify a read conflict.
inductive Abort where
  | changedRead | staleHistory | unspecified
  deriving DecidableEq

def abortVerdict (preDispatch : Bool) (reason : Abort) : Verdict :=
  if preDispatch && reason == .changedRead then retry else terminal

theorem retry_read_only (pre : Bool) (reason : Abort) :
    abortVerdict pre reason = retry ↔ pre = true ∧ reason = .changedRead := by
  cases reason <;> cases pre <;> decide

theorem retry_does_not_certify_read :
    abortVerdict true .changedRead ≠ success ∧
    combine [abortVerdict true .changedRead, unknown] = unknown ∧
    combine [abortVerdict true .changedRead, terminal] = terminal ∧
    abortVerdict true .staleHistory ≠ retry := by decide

end Flashlight.Projection.Operations
