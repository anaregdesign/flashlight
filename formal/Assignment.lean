import Pipeline

namespace Flashlight.Projection.Assignment

open Pipeline

/-!
# Concurrent control scans

Each input has a fixed position in the scan. Lane k processes positions
k, k+8, ... sequentially. A lane publishes to the corresponding position;
the supervisor joins all lanes before reading any result.
-/

def lane (i : Nat) := i % 8
def turn (i : Nat) := i / 8

theorem bounded_scan (n i : Nat) (inside : i < n) :
    lane i < min n 8 ∧ turn i < (n + 7) / 8 ∧ lane i + 8 * turn i = i := by
  unfold lane turn
  omega

theorem unique_position (i j : Nat) (same : lane i = lane j) (round : turn i = turn j) :
    i = j := by
  unfold lane at same
  unfold turn at round
  omega

theorem simultaneous_limit (n : Nat) : min n 8 ≤ 8 := by omega

-- Even a complete response list is unsafe if appended in completion order.
theorem completion_order_swaps_guards :
    let revisions := [3, 7]
    let replies := [7, 3]
    replies.length = revisions.length ∧ replies[0]? ≠ revisions[0]? := by decide

structure Observation where
  incarnation : Nat
  revision : Nat
  roster : Nat
  deriving DecidableEq

-- A validated slot binds the original index to its result. Missing evidence
-- also models a failed Inspect. Discovery distinguishes a complete empty
-- roster (park) from no roster. The chosen epoch is pinned for the process.
structure Scan (n : Nat) where
  cluster : Nat
  slot : Fin n → Option Observation
  members : Option (List Nat)

def admissible (s : Scan n) (v : Fin n → Observation) : Prop :=
  s.members.isSome ∧ ∀ i, s.slot i = some (v i) ∧ (v i).incarnation = s.cluster

theorem incomplete_vector (s : Scan n) (v : Fin n → Observation) (i : Fin n)
    (missing : s.slot i = none) : ¬ admissible s v := by
  intro h
  have := (h.2 i).1
  simp [missing] at this

theorem mixed_clusters (s : Scan n) (v : Fin n → Observation) (i j : Fin n)
    (mixed : (v i).incarnation ≠ (v j).incarnation) : ¬ admissible s v :=
  fun h => mixed ((h.2 i).2.trans (h.2 j).2.symm)

theorem failed_discovery (s : Scan n) (v : Fin n → Observation)
    (missing : s.members = none) : ¬ admissible s v := by
  simp [admissible, missing]

theorem exact_vector (s : Scan n) (v w : Fin n → Observation)
    (a : admissible s v) (b : admissible s w) : v = w := by
  funext i
  exact Option.some.inj ((a.2 i).1.symm.trans (b.2 i).1)

-- Filling a missing slot with revision zero can accidentally authorize a
-- write to a Group that has never had a control change.
theorem missing_is_not_zero :
    let lost : Option Nat := none
    let current := 0
    lost.getD 0 = current ∧ lost ≠ some current := by decide

-- The existing pipeline models a conditional assignment at a single
-- partition. Other partitions may still be unchanged after a failed plan.
def submit (c : Control Key) (s : Scan n) (v : Fin n → Observation)
    (i : Fin n) (revision winner : Nat) (_ready : admissible s v) :=
  assign c s.cluster (v i).revision revision winner

theorem stale_cas (c : Control Key) (s : Scan n) (v : Fin n → Observation)
    (i : Fin n) (revision winner : Nat) (ready : admissible s v)
    (stale : s.slot i ≠ some ⟨c.window.fence.incarnation, c.revision, (v i).roster⟩) :
    submit c s v i revision winner ready = c := by
  apply stale_inspect
  by_cases cluster : s.cluster = c.window.fence.incarnation
  · right
    left
    intro revisionEq
    apply stale
    rw [(ready.2 i).1]
    have incarnation := (ready.2 i).2.trans cluster
    simp [← incarnation, ← revisionEq]
  · exact Or.inl cluster

theorem partial_keeps_cursor (c : Control Key) (s : Scan n) (v : Fin n → Observation)
    (i : Fin n) (revision winner : Nat) (attempted : Bool) (ready : admissible s v) :
    let after := if attempted then submit c s v i revision winner ready else c
    Trace c.window after.window ∧ after.window.next = c.window.next := by
  cases attempted
  · exact ⟨.refl, rfl⟩
  · exact assignment_trace _ _ _ _ _

/-!
# Joining a canceled subscription

The per-partition supervisor is the only writer of the task state. An
ownership read can be stale by the time the current subscription exits.
Cancellation requests a drain. Joining waits for a running Step to return
and requires a new observation before starting another subscription.
-/

inductive Task where
  | idle
  | active (generation : Nat)
  | draining (generation : Nat)
  | recheck (generation : Nat)
  | stopped
  deriving DecidableEq

inductive Event where
  | ours (generation : Nat)
  | lost
  | retry
  | joined
  | terminal
  | unknown
  deriving DecidableEq

def step : Task → Event → Task
  | .stopped, _ => .stopped
  | _, .terminal | _, .unknown => .stopped
  | .active g, .joined | .draining g, .joined => .recheck g
  | _, .joined => .stopped
  | t, .retry => t
  | .draining g, _ => .draining g
  | .active g, .lost => .draining g
  | .active g, .ours k => if k = g then .active g else .draining g
  | .recheck g, .ours k => if g < k then .active k else .stopped
  | .idle, .ours k => .active k
  | _, .lost => .idle

-- One missed ownership change suffices to invalidate a cached identity.
theorem cached_assignment_can_be_wrong :
    let before := Event.ours 8
    let after := Event.lost
    step (.recheck 6) before = .active 8 ∧ step (.recheck 6) after = .idle := by decide

theorem no_overlap (g : Nat) (events : List Event) (waiting : Event.joined ∉ events) :
    events.foldl step (.draining g) = .draining g ∨
    events.foldl step (.draining g) = .stopped := by
  have halt (rest : List Event) : rest.foldl step .stopped = .stopped := by
    induction rest <;> simp_all [step]
  induction events with
  | nil => exact Or.inl rfl
  | cons e rest ih =>
    simp only [List.mem_cons, not_or] at waiting
    have tail := ih waiting.2
    cases e <;> simp_all [step]

theorem fresh_after_drain (g k : Nat) (newer : g < k) :
    step (.active g) .lost = .draining g ∧
    step (.draining g) .joined = .recheck g ∧
    step (.recheck g) .retry = .recheck g ∧
    step (.recheck g) (.ours g) = .stopped ∧
    step (.recheck g) (.ours k) = .active k := by
  simp [step, newer]

theorem stop_on_failure (t : Task) :
    step t .terminal = .stopped ∧ step t .unknown = .stopped := by
  cases t <;> simp [step]

-- Local cancellation can race a successful guarded update. The durable
-- assignment still invalidates old tokens, even if the owner returns.
theorem token_after_return (s : Window Key) (t : Ticket Key) (live : currentTicket s t)
    (other : Nat) (changed : s.fence.owner ≠ other) :
    let back := rotate (rotate s other) s.fence.owner
    back.next = s.next ∧ back.fence.owner = s.fence.owner ∧
    back.fence.generation = s.fence.generation + 2 ∧ ¬ currentTicket back t := by
  refine ⟨?_, ?_, ?_, return_after_takeover s t live other changed⟩ <;>
    simp [rotate, revoke, changed, Ne.symm changed]

/-!
# Recovery and observation timing

An interrupted Rebalance is a sequence of independent conditional writes.
A lost reply can hide a committed assignment. The next controller pass
rereads all revisions before planning, even after zero confirmed writes.
-/

theorem lost_reply (c : Control Key) (r winner other : Nat) (newer : c.roster < r) :
    let applied := assign c c.window.fence.incarnation c.revision r winner
    applied.revision = c.revision + 1 ∧
    assign applied c.window.fence.incarnation c.revision (r+1) other = applied ∧
    (assign applied applied.window.fence.incarnation applied.revision (r+1) other).revision =
      c.revision + 2 := by
  simp [assign, newer]

inductive Result where
  | ok
  | transient
  | fatal
  deriving DecidableEq

def classify (observations : List Result) :=
  if .fatal ∈ observations then Result.fatal
  else if .transient ∈ observations then Result.transient else Result.ok

theorem retry_cannot_mask_failure (observations : List Result)
    (permanent : .fatal ∈ observations) : classify observations = .fatal := by
  simp [classify, permanent]

theorem clean_scan (observations : List Result) :
    classify observations = .ok ↔ ∀ r ∈ observations, r = .ok := by
  constructor
  · intro clean r mem
    cases r <;> simp [classify, mem] at clean ⊢
    split at clean <;> contradiction
  · intro valid
    have noFatal : Result.fatal ∉ observations := fun h => by cases valid .fatal h
    have noRetry : Result.transient ∉ observations := fun h => by cases valid .transient h
    simp [classify, noFatal, noRetry]

-- A per-RPC bound and a fair scheduler are assumptions. This bounds only
-- the longest lane and the subsequent timer, excluding discovery, control
-- writes, target scans, task drain and any scheduler delay.
theorem scan_work (n i rpc jitter : Nat) (inside : i < n)
    (delay : jitter ≤ 4000) :
    8000 ≤ 8000 + jitter ∧ (turn i + 1) * rpc + (8000 + jitter) ≤ ((n + 7) / 8) * rpc + 12000 := by
  have rounds := (bounded_scan n i inside).2.1
  have work := Nat.mul_le_mul_right rpc (show turn i + 1 ≤ (n + 7) / 8 by omega)
  omega

-- One page of the pinned layout. The CAS vector budget is independent
-- of the number of concurrent calls.
def pageEnd (i n : Nat) := min n (i + 256)

theorem page_progress (i n : Nat) (h : i < n) :
    i < pageEnd i n ∧ pageEnd i n ≤ n ∧ pageEnd i n - i ≤ 256 := by
  unfold pageEnd
  omega

def acceptsLayout (count revision seen observed : Nat) (same : Bool) : Bool :=
  same && 0 < count && 8 * count ≤ 1048576 && count == seen &&
    revision != 0 && revision == observed

theorem layout_exact (n r seen actual : Nat) (same : Bool) :
    acceptsLayout n r seen actual same = true ↔
      same = true ∧ 0 < n ∧ n ≤ 131072 ∧ n = seen ∧ r ≠ 0 ∧ r = actual := by
  simp [acceptsLayout, and_assoc]
  omega

theorem stale_layout (n r k seen : Nat) (same : Bool) (changed : r ≠ k) :
    acceptsLayout n r seen k same = false := by
  simp [acceptsLayout, changed]

end Flashlight.Projection.Assignment
