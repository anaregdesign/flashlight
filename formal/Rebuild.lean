import Projection

namespace Flashlight.Projection.Rebuild

/-!
A page can be subdivided. Expand each subtransaction's outcome to every
key it handles. Only final decisions are recorded, after any definite
conflict retries. The sweep itself never sends a subscription ACK.
-/

-- A checkpoint at scan time loses the second key after a partial failure.
theorem scan_position_skips_failed_key :
    let scanned := [1, 2]
    let applied := [1]
    2 ∈ scanned ∧ 2 ∉ applied ++ scanned.drop scanned.length := by decide

-- Advancing by the length of the first successful subdivision can also
-- skip a key if results complete out of order.
theorem completion_count_can_skip :
    let scanned := [1, 2]
    let applied := [2]
    1 ∉ applied ++ scanned.drop applied.length := by decide

def confirmed (n : Nat) (results : List Outcome) : Bool :=
  decide (n ≤ 8 ∧ n > 0 ∧ n = results.length) && results.all durable

theorem complete_page (n : Nat) (results : List Outcome) :
    confirmed n results = true ↔
      n ≤ 8 ∧ n > 0 ∧ n = results.length ∧ ∀ r ∈ results, r = .committed := by
  have ok : ∀ x, durable x = true ↔ x = .committed := by
    intro x
    cases x <;> simp [durable]
  simp [confirmed, List.all_eq_true, ok, and_assoc]

theorem unknown_blocks_checkpoint (n : Nat) (results : List Outcome) (effect : Bool)
    (ambiguous : .unknown effect ∈ results) : confirmed n results = false := by
  cases h : confirmed n results with
  | false => rfl
  | true => cases (complete_page n results).mp h |>.2.2.2 _ ambiguous

/-!
The run identifies one uninterrupted maintenance window. Incarnation
distinguishes a restored namespace with an otherwise identical manifest.
-/

structure Scope where
  space : Nat
  manifest : Nat
  incarnation : Nat
  run : Nat
  deriving DecidableEq

theorem same_manifest_after_restore :
    let old : Scope := ⟨7, 8, 1, 9⟩
    let restored : Scope := { old with incarnation := 2 }
    old.space = restored.space ∧ old.manifest = restored.manifest ∧
      old.run = restored.run ∧ old ≠ restored := by decide

-- Even a correct checksum and the same cluster cannot detect a resumed
-- writer. Here the old prefix is [1] and a new key 0 precedes it.
theorem writes_behind_checkpoint :
    0 ∈ [0, 1, 2] ∧ 0 ∉ ([0, 1, 2] : List Nat).filter (fun k => decide (1 < k)) := by decide

-- Seeking the next prefix instead of the next key skips extensions.
theorem next_prefix_skips_extension :
    let key : List Nat := [97]
    let extension := key ++ [97]
    key ++ [0] ≤ extension ∧ extension < [98] := by decide

-- Ranks abstract the stable order on (collection, encoded primary key).
-- An empty checkpoint always starts at the beginning.
def resumeAt (saved current : Scope) (last : Option Nat) (keys : List Nat) :
    Option (List Nat) :=
  if saved ≠ current then none
  else some (match last with
    | none => keys
    | some k => keys.filter fun i => decide (k < i))

theorem rejects_mismatch (saved current : Scope) (last : Option Nat) (keys : List Nat)
    (mismatch : saved.space ≠ current.space ∨ saved.manifest ≠ current.manifest ∨
      saved.incarnation ≠ current.incarnation ∨ saved.run ≠ current.run) :
    resumeAt saved current last keys = none := by
  have different : saved ≠ current := by
    intro eq
    subst current
    simp at mismatch
  simp [resumeAt, different]

theorem exact_suffix (scope : Scope) (before after : List Nat) (k : Nat)
    (ordered : (before ++ k :: after).Pairwise (· < ·)) :
    resumeAt scope scope (some k) (before ++ k :: after) = some after := by
  obtain ⟨_, tail, less⟩ := List.pairwise_append.mp ordered
  have skipped : before.filter (fun i => decide (k < i)) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro i hi
    have lt := less _ hi k List.mem_cons_self
    simp [Nat.not_lt.mpr (Nat.le_of_lt lt)]
  have kept : after.filter (fun i => decide (k < i)) = after := by
    apply List.filter_eq_self.mpr
    intro i hi
    exact decide_eq_true (List.pairwise_cons.mp tail |>.1 i hi)
  simp [resumeAt, List.filter_append, skipped, kept]

/-!
Checkpoint publication can fail after the page takes effect. Earlier
checkpoints are safe, because subsequent attempts perform new guarded
reads. The ghost history records the confirmed keys. A failed partial
page can leave more reconciled keys than this lower bound.
-/

theorem in_place_file_can_tear :
    let old := [0, 1]
    let next := [1, 2]
    let torn := next.take 1 ++ old.drop 1
    torn ≠ old ∧ torn ≠ next := by decide

structure Sweep where
  saved : List Nat
  repaired : List Nat
  cursor : Nat

def advance (s : Sweep) (page : List Nat) (results : List Outcome) (published : Bool) : Sweep :=
  if confirmed page.length results then
    { s with
      repaired := s.repaired ++ page
      saved := if published then s.saved ++ page else s.saved }
  else s

def Safe (keys : List Nat) (cursor : Nat) (s : Sweep) : Prop :=
  (∃ pending, keys = s.saved ++ pending) ∧ s.saved ⊆ s.repaired ∧
  s.repaired ⊆ keys ∧ s.cursor = cursor

theorem initial_safe (keys : List Nat) (cursor : Nat) :
    Safe keys cursor ⟨[], [], cursor⟩ := by
  exact ⟨⟨keys, rfl⟩, List.Subset.refl _, List.nil_subset _, rfl⟩

theorem safe_step (keys : List Nat) (cursor : Nat) (s : Sweep)
    (page rest : List Nat) (results : List Outcome) (published : Bool)
    (safe : Safe keys cursor s) (scan : keys = s.saved ++ page ++ rest) :
    Safe keys cursor (advance s page results published) := by
  unfold advance
  split
  · have covered : s.repaired ++ page ⊆ keys := by
      intro k hk
      rcases List.mem_append.mp hk with old | fresh
      · exact safe.2.2.1 old
      · rw [scan]
        exact List.mem_append_left _ (List.mem_append_right _ fresh)
    cases published with
    | false =>
      exact ⟨safe.1, fun _ h => List.mem_append_left _ (safe.2.1 h), covered, safe.2.2.2⟩
    | true =>
      refine ⟨⟨rest, scan⟩, ?_, covered, safe.2.2.2⟩
      intro k hk
      rcases List.mem_append.mp hk with old | fresh
      · exact List.mem_append_left _ (safe.2.1 old)
      · exact List.mem_append_right _ fresh
  · exact safe

theorem failed_publish_preserves_position (s : Sweep) (page : List Nat)
    (results : List Outcome) : (advance s page results false).saved = s.saved := by
  unfold advance
  split <;> rfl

-- A crash can leave the previous checkpoint intact and any subset of
-- extra coherent effects. The next page may have a different size.
inductive Trace (keys : List Nat) (cursor : Nat) : Sweep → Prop
  | start : Trace keys cursor ⟨[], [], cursor⟩
  | more {s : Sweep} (prior : Trace keys cursor s)
      (page rest : List Nat) (results : List Outcome) (published : Bool)
      (scan : keys = s.saved ++ page ++ rest) :
      Trace keys cursor (advance s page results published)

theorem trace_safe {keys : List Nat} {cursor : Nat} {s : Sweep}
    (trace : Trace keys cursor s) : Safe keys cursor s := by
  induction trace with
  | start => exact initial_safe _ _
  | more _ page rest results published scan ih =>
    exact safe_step _ _ _ page rest results published ih scan

theorem restart_from_confirmed_key {keys : List Nat} {cursor : Nat} {s : Sweep}
    (scope : Scope) (trace : Trace keys cursor s) (ordered : keys.Pairwise (· < ·))
    (before : List Nat) (last : Nat) (saved : s.saved = before ++ [last]) :
    ∃ pending, resumeAt scope scope (some last) keys = some pending ∧
      keys = s.saved ++ pending ∧ s.saved ⊆ s.repaired := by
  obtain ⟨⟨pending, split⟩, covered, _⟩ := trace_safe trace
  refine ⟨pending, ?_, split, covered⟩
  rw [saved, List.append_assoc, List.singleton_append] at split
  rw [split] at ordered ⊢
  exact exact_suffix scope before pending last ordered

-- Apply the projection convergence theorem to the confirmed history.
-- Additional effects from incomplete pages may be included in the initial
-- coherent shadow or visited again. The source stays stable for this run.
theorem complete_sweep (d : Definition Nat Body Row) (keys : List Nat)
    (cursor : Nat) (s : Sweep) (initial final : Shadow Nat Body)
    (safe : Safe keys cursor s) (finished : keys = s.saved)
    (distinct : keys.Nodup) (unchanged : ∀ k, k ∉ keys → initial k = final k) :
    catchUp d final (materialize d keys initial) s.repaired = materialize d keys final ∧
      s.cursor = cursor := by
  refine ⟨converges d keys initial final s.repaired distinct
    (fun _ h => safe.2.2.1 h) ?_, safe.2.2.2⟩
  intro k absent
  apply unchanged
  rw [finished]
  exact fun h => absent (safe.2.1 h)

end Flashlight.Projection.Rebuild
