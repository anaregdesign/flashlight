import Projection

namespace Flashlight.DocumentTTL

-- Names and IDs are opaque labels. ID order abstracts physical key order
-- within one Collection. A policy change fences old work, even if re-enabled.
structure Scope where
  space : Nat
  history : Nat
  collection : Nat
  policy : Nat
  enabled : Bool
  deriving DecidableEq

structure Metadata where
  selected : Bool
  deadline : Option Int
  deriving DecidableEq

structure Candidate where
  scope : Scope
  key : Nat
  version : Int
  deadline : Int
  deriving DecidableEq

abbrev Record := Option (Stored Metadata)
abbrev Store := Image Nat Metadata Nat
abbrev Index := Nat → Metadata → List Nat

-- TTL-01. A missing or invalid deadline never authorizes cleanup.
def observe (s : Scope) (k : Nat) (now : Int) (record : Record) : Option Candidate := do
  let doc ← visible record
  let d ← doc.body.deadline
  if s.enabled && doc.body.selected && decide (minTime ≤ d ∧ d ≤ maxTime ∧ d ≤ now ∧ now ≤ maxTime) then
    return ⟨s, k, doc.updated, d⟩
  else none

def Eligible (s : Scope) (k : Nat) (now : Int) (record : Record) (c : Candidate) : Prop :=
  c.scope = s ∧ c.key = k ∧ s.enabled = true ∧
    minTime ≤ c.deadline ∧ c.deadline ≤ maxTime ∧ c.deadline ≤ now ∧ now ≤ maxTime ∧
    ∃ doc, record = some (.live doc) ∧ doc.updated = c.version ∧
      doc.body.selected = true ∧ doc.body.deadline = some c.deadline

theorem observe_iff (s : Scope) (k : Nat) (now : Int) (r : Record) (c : Candidate) :
    observe s k now r = some c ↔ Eligible s k now r c := by
  obtain ⟨sc, id, v, t⟩ := c
  rcases r with _ | (_ | ⟨⟨selected, _ | d⟩, created, updated⟩) <;>
    simp [observe, Eligible, visible, Option.bind_eq_bind, Option.bind]
  split <;> simp_all <;> grind

-- TTL-02. The current record at validation can differ from every scan read.
-- The revision check links the fresh read to this cut (validated_plan_matches_live).
structure Attempt where
  current : Scope
  key : Nat
  now : Int
  hint : Candidate
  matched : Bool
  size : RequestSize
  outcome : Outcome

def batch (a : Attempt) : List (Operation Nat Metadata) :=
  [⟨a.key, .updated a.hint.version, .delete⟩]

def plan (index : Index) (before : Store) (a : Attempt) : Option Store :=
  if observe a.current a.key a.now (before a.key).record = some a.hint then
    admit a.matched a.size (prepare index before (batch a) a.now)
  else none

def Allowed (before : Store) (a : Attempt) : Prop :=
  Eligible a.current a.key a.now (before a.key).record a.hint ∧ a.matched ∧ a.size.fits

theorem plan_iff (index : Index) (before : Store) (a : Attempt) :
    (plan index before a).isSome = true ↔ Allowed before a := by
  unfold plan Allowed
  split <;> rename_i result <;> rw [observe_iff] at result
  · obtain ⟨doc, live, version, _⟩ := result.2.2.2.2.2.2.2
    simp only [result, true_and]
    simp [admit, prepare, planStamp, batch, guards, live, visible, check, version, isPut]
  · simp_all

theorem replacement_safe (index : Index) (before after : Store) (a : Attempt)
    (body : Metadata) (wall : Int) (old : lastTime (before a.key).record = a.hint.version)
    (put : prepare index before [⟨a.key, .any, .put body⟩] wall = some after) :
    plan index after a = none := by
  obtain ⟨_, _, _, _, fresh⟩ := prepared_puts_share_fresh_stamp index before after _ wall
    put (by simp) (by rfl)
  obtain ⟨lt, _, eq⟩ := fresh _ List.mem_cons_self body rfl
  cases h : plan index after a with
  | none => rfl
  | some planned =>
    have ok := (plan_iff index after a).mp (by simp [h])
    obtain ⟨doc, live, version, _⟩ := ok.1.2.2.2.2.2.2.2
    rw [old] at lt
    rw [live, lastTime] at eq
    omega

-- TTL-03. Use exactly the primary decision and the publication obligation
-- of a regular guarded Delete. No acknowledgement or relay is modeled here.
def step (index : Index) (before : Store) (a : Attempt) : Store :=
  publish before (plan index before a) a.outcome

def changes (index : Index) (enabled : Nat → Bool) (before : Store) (a : Attempt) (k : Nat) :=
  Projection.obligations enabled before (batch a) (plan index before a) a.outcome k

theorem atomic_delete (index : Index) (enabled : Nat → Bool) (before : Store) (a : Attempt) :
    let after := step index before a
    let notices := changes index enabled before a
    (Allowed before a ∧ Projection.tookEffect a.outcome →
      (after a.key).record = some (.marker a.hint.version) ∧
      (after a.key).entries = [] ∧
      notices a.key = (if enabled a.key then [.delete] else []) ∧
      ∀ k, k ≠ a.key → after k = before k ∧ notices k = []) ∧
    (¬ (Allowed before a ∧ Projection.tookEffect a.outcome) →
      after = before ∧ ∀ k, notices k = []) := by
  dsimp only [step, changes]
  constructor
  · rintro ⟨ok, took⟩
    obtain ⟨doc, live, version, _⟩ := ok.1.2.2.2.2.2.2.2
    have prepared : plan index before a = some (writes index none before (batch a)) := by
      have accepted := (observe_iff _ _ _ _ _).mpr ok.1
      rw [plan, ite_eq_left accepted, admit, ite_eq_left ok.2]
      simp [prepare, planStamp, batch, guards, live, visible, check, version, isPut]
    have done : ∀ p : Store, publish before (some p) a.outcome = p := by
      intro p
      cases h : a.outcome with
      | unknown b => cases b <;> simp_all only [Projection.tookEffect, publish, Option.getD_some,
          Bool.false_eq_true]
      | _ => simp_all only [Projection.tookEffect, publish, Option.getD_some, Bool.false_eq_true]
    rw [prepared, done]
    simp [writes, batch, applyOne, edit, live, visible, version, slotFor,
      Projection.obligations, Projection.lane, Projection.notice, took]
    intro k ne
    simp [ne]
  · intro failed
    have reject : plan index before a = none ∨ Projection.tookEffect a.outcome = false := by
      by_cases ok : Allowed before a
      · exact Or.inr (Bool.eq_false_iff.mpr (fun effect => failed ⟨ok, effect⟩))
      · exact Or.inl (by simpa using
          (show ¬ (plan index before a).isSome = true from mt (plan_iff _ _ _).mp ok))
    have unchanged := Projection.no_effect_no_notice enabled before (batch a) _ _ a.key reject
    exact ⟨unchanged.1, fun k =>
      (Projection.no_effect_no_notice enabled before (batch a) _ _ k reject).2⟩

theorem trace_consistent (index : Index) (initial : Store) (attempts : List Attempt)
    (ok : IndexConsistent index initial) :
    IndexConsistent index (attempts.foldl (step index) initial) := by
  induction attempts generalizing initial with
  | nil => exact ok
  | cons a tail ih =>
    apply ih
    unfold step plan
    split
    · exact guarded_publication_preserves_covering_rows _ _ _ _ _ _ _ ok
    · rw [show publish initial none a.outcome = initial from
        (publication_has_no_partial_image initial none _).elim id id]
      exact ok

-- A scheduler can retain one observation for one submission. The hidden
-- didCommit bit is unavailable to scheduling. A fresh primary read may
-- generate the same values if the first transaction did not take effect.
inductive Event
  | read (scope : Scope) (key : Nat) (now : Int) (primary : Record)
  | submit (outcome : Outcome)
  | restart

def issued : Option Candidate → List Event → List Candidate
  | _, [] => []
  | _, .read s k now r :: tail => issued (observe s k now r) tail
  | pending, .submit _ :: tail => pending.toList ++ issued none tail
  | _, .restart :: tail => issued none tail

theorem needs_read (events : List Event) (pending : Option Candidate)
    (c : Candidate) (sent : c ∈ issued pending events) :
    (pending = some c ∧ ∃ out rest, events = .submit out :: rest) ∨
    ∃ pre s k now r out post, events = pre ++ .read s k now r :: .submit out :: post ∧
      Eligible s k now r c := by
  induction events generalizing pending with
  | nil => simp [issued] at sent
  | cons e tail ih =>
    have later : ∀ p, c ∈ issued p tail → p ≠ some c →
        ∃ pre s k now r out post, e :: tail = pre ++ .read s k now r :: .submit out :: post ∧
          Eligible s k now r c := by
      intro p here different
      obtain ⟨pre, s, k, now, r, out, post, eq, ok⟩ :=
        (ih p here).resolve_left (fun h => different h.1)
      exact ⟨e :: pre, s, k, now, r, out, post, by rw [eq, List.cons_append], ok⟩
    cases e with
    | read s k now r =>
      right
      rcases ih _ sent with ⟨found, out, rest, eq⟩ | ⟨pre, s', k', t', r', out, post, eq, ok⟩
      · exact ⟨[], s, k, now, r, out, rest, by rw [eq, List.nil_append],
          (observe_iff _ _ _ _ _).mp found⟩
      · exact ⟨.read s k now r :: pre, s', k', t', r', out, post,
          by rw [eq, List.cons_append], ok⟩
    | submit outcome =>
      simp only [issued, List.mem_append, Option.mem_toList] at sent
      rcases sent with found | after
      · exact Or.inl ⟨found, outcome, tail, rfl⟩
      · exact Or.inr (later none after (by simp))
    | restart => exact Or.inr (later none sent (by simp))

theorem unknown_needs_reconciliation (c : Candidate) (effect : Bool) (tail : List Event) :
    issued (some c) (.submit (.unknown effect) :: tail) = c :: issued none tail ∧
    ∀ next ∈ issued none tail, ∃ pre s k now r out post,
      tail = pre ++ .read s k now r :: .submit out :: post ∧ Eligible s k now r next := by
  exact ⟨rfl, fun next sent => (needs_read tail none next sent).resolve_left (by simp)⟩

-- TTL-04. Each call supplies its own ordered physical key set. This
-- denotes an exclusive seek, not materialization of the set by a worker.
structure Cursor where
  scope : Scope
  last : Nat
  deriving DecidableEq

def remaining (s : Scope) (saved : Option Cursor) (keys : List Nat) : List Nat :=
  match saved with
  | some c => if c.scope = s then keys.filter (c.last < ·) else keys
  | none => keys

def page (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat) :=
  (remaining s saved keys).take budget

def advance (s : Scope) (consumed : List Nat) : Option Cursor :=
  consumed.getLast?.map (fun k => ⟨s, k⟩)

theorem bounded (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat) :
    (page s saved budget keys).length ≤ budget := by
  simpa [page] using Nat.min_le_left budget (remaining s saved keys).length

theorem first_pass (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat)
    (reset : ∀ c, saved = some c → c.scope ≠ s) :
    page s saved budget keys = keys.take budget := by
  cases saved with
  | none => rfl
  | some c => simp [page, remaining, reset c rfl]

theorem progresses (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat)
    (positive : 0 < budget) (left : remaining s saved keys ≠ []) :
    page s saved budget keys ≠ [] := by
  simp [page, left, Nat.ne_of_gt positive]

theorem late_insertion (s : Scope) :
    let first := page s none 1 [2]
    let later := page s (advance s first) 1 [1, 2]
    first = [2] ∧ later = [] ∧ page s (advance s later) 1 [1, 2] = [1] := by
  simp [page, remaining, advance]

def candidates (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat)
    (now : Int) (read : Nat → Record) : List Candidate :=
  (page s saved budget keys).filterMap fun k => observe s k now (read k)

theorem work_bound (s : Scope) (saved : Option Cursor) (budget : Nat) (keys : List Nat)
    (now : Int) (read : Nat → Record) :
    (candidates s saved budget keys now read).length ≤ budget :=
  Nat.le_trans (List.length_filterMap_le _ _) (bounded s saved budget keys)

def empty : Store := fun _ => ⟨none, []⟩

theorem initial_consistent (index : Index) : IndexConsistent index empty := fun _ => rfl

-- Executable traces start from no records and use the real model's Put,
-- Delete, admission and unknown outcomes. A visible body alone does not
-- prove version equality after renewal or recreation.
namespace Examples

def scope : Scope := ⟨1, 1, 1, 1, true⟩
def index : Index := fun _ _ => [7]
def hint : Candidate := ⟨scope, 1, 2, 10⟩
def attempt : Attempt := ⟨scope, 1, 10, hint, true, ⟨1, 2, 100, 20, 30⟩, .committed⟩

def applyChange (before : Store) (op : Change Metadata) (wall : Int) :=
  publish before (prepare index before [⟨1, .any, op⟩] wall) .committed

def original := applyChange empty (.put ⟨true, some 10⟩) 2
def renewed := applyChange original (.put ⟨true, some 20⟩) 3
def removed := step index original attempt
def recreated := applyChange removed (.put ⟨true, some 10⟩) 1

theorem boundary :
    observe scope 1 9 (original 1).record = none ∧
    observe scope 1 10 (original 1).record = some hint ∧
    observe scope 1 11 (original 1).record = some hint ∧
    observe scope 1 (maxTime + 1) (original 1).record = none ∧
    observe { scope with enabled := false } 1 10 (original 1).record = none ∧
    observe scope 1 10 ((applyChange empty (.put ⟨false, some 10⟩) 2) 1).record = none ∧
    observe scope 1 10 ((applyChange empty (.put ⟨true, none⟩) 2) 1).record = none ∧
    observe scope 1 10 ((applyChange empty (.put ⟨true, some (minTime - 1)⟩) 2) 1).record = none := by
  decide

theorem stale_replica :
    observe scope 1 10 (original 1).record = some hint ∧
    (plan index renewed attempt).isSome = false ∧
    (plan index renewed { attempt with now := 20 }).isSome = false ∧
    (plan index original { attempt with matched := false }).isSome = false ∧
    (plan index original { attempt with now := 9 }).isSome = false ∧
    (plan index original { attempt with current.space := 2 }).isSome = false ∧
    (plan index original { attempt with current.collection := 2 }).isSome = false ∧
    (plan index original { attempt with current.history := 2 }).isSome = false ∧
    (plan index original { attempt with current.policy := 2 }).isSome = false ∧
    (plan index original { attempt with hint.key := 2 }).isSome = false ∧
    (plan index original { attempt with hint.deadline := 9 }).isSome = false ∧
    (plan index original { attempt with size.mutations := 128 }).isSome = false := by
  decide

theorem concurrent_collectors :
    (original 1).entries.length = 1 ∧
    (removed 1).entries.length = 0 ∧
    changes index (fun _ => true) original attempt 1 = [.delete] ∧
    (plan index removed attempt).isSome = false ∧
    changes index (fun _ => true) removed attempt 1 = [] := by
  decide

-- A deadline-only collector using an unconditional Delete would remove
-- the replacement. The version check rejects even the same deadline.
theorem deadline_alone_loses_recreation :
    observe scope 1 10 (original 1).record = some hint ∧
    observe scope 1 10 (recreated 1).record = some { hint with version := 3 } ∧
    (plan index recreated attempt).isSome = false ∧
    (visible ((applyChange recreated .delete 10) 1).record).isSome = false := by
  decide

theorem lost_reply :
    let after := fun effect => step index original { attempt with outcome := .unknown effect }
    let retry := fun effect => issued (some hint)
      [.submit (.unknown effect), .submit .committed, .restart, .submit .committed,
       .read scope 1 10 (after effect 1).record, .submit .committed]
    retry true = [hint] ∧ retry false = [hint, hint] := by
  decide

end Examples
end Flashlight.DocumentTTL
