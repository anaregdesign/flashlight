import Std

namespace Flashlight

/-!
Key denotes a complete (collection, document ID) pair. Bodies in Put operations
have already passed validation and mask merging. An index row is owned by its
document key, including when two documents have the same indexed field values.
-/

def minTime : Int := -62135596800000000
def maxTime : Int := 253402300799999999

def nextTime (wall prior : Int) : Option Int :=
  if minTime ≤ wall ∧ wall ≤ maxTime ∧ prior < maxTime then
    some (max wall (prior + 1))
  else none

theorem nextTime_valid_and_fresh {wall prior assigned : Int}
    (h : nextTime wall prior = some assigned) :
    minTime ≤ assigned ∧ assigned ≤ maxTime ∧ prior < assigned := by
  unfold nextTime at h
  split at h
  · have ht := Option.some.inj h
    omega
  · contradiction

theorem nextTime_exhausted (wall : Int) : nextTime wall maxTime = none := by
  simp [nextTime]

structure Document (Body : Type) where
  body : Body
  created : Int
  updated : Int

-- A marker replaces a live document at the same physical key. A key that
-- has never been written has no record. Only a live record is user-visible.
inductive Stored (Body : Type)
  | live (doc : Document Body)
  | marker (updated : Int)

def visible : Option (Stored Body) → Option (Document Body)
  | some (.live doc) => some doc
  | _ => none

def lastTime : Option (Stored Body) → Int
  | some (.live doc) => doc.updated
  | some (.marker updated) => updated
  | none => minTime - 1

structure Slot (Body Row : Type) where
  record : Option (Stored Body)
  entries : List (Row × Document Body)

abbrev Image (Key Body Row : Type) := Key → Slot Body Row

inductive Guard
  | any
  | exists (present : Bool)
  | updated (expected : Int)

inductive Change (Body : Type)
  | put (body : Body)
  | delete
  | check

structure Operation (Key Body : Type) where
  key : Key
  guard : Guard
  change : Change Body

def check (current : Option (Document Body)) : Guard → Bool
  | .any => true
  | .exists present => current.isSome == present
  | .updated expected => (current.map Document.updated) == some expected

def isPut (op : Operation Key Body) : Bool :=
  match op.change with
  | .put _ => true
  | _ => false

def covering (index : Key → Body → List Row) (key : Key) (doc : Document Body) :
    List (Row × Document Body) :=
  (index key doc.body).map (fun row => (row, doc))

def slotFor (index : Key → Body → List Row) (key : Key) (record : Option (Stored Body)) :
    Slot Body Row :=
  ⟨record, ((visible record).map (covering index key)).getD []⟩

def edit (index : Key → Body → List Row) (stamp : Option Int)
    (op : Operation Key Body) (prior : Slot Body Row) : Slot Body Row :=
  match op.change with
  | .check => prior
  | .delete =>
    match visible prior.record with
    | none => prior
    | some doc => slotFor index op.key (some (.marker doc.updated))
  | .put body =>
    match stamp with
    | none => prior -- Unreachable after successful preparation of a Put.
    | some assigned =>
      let created := ((visible prior.record).map Document.created).getD assigned
      slotFor index op.key (some (.live ⟨body, created, assigned⟩))

def applyOne [DecidableEq Key] (index : Key → Body → List Row) (stamp : Option Int)
    (image : Image Key Body Row) (op : Operation Key Body) : Image Key Body Row :=
  fun key => if key = op.key then edit index stamp op (image key) else image key

def writes [DecidableEq Key] (index : Key → Body → List Row) (stamp : Option Int)
    (image : Image Key Body Row) (ops : List (Operation Key Body)) : Image Key Body Row :=
  ops.foldl (applyOne index stamp) image

def putFloor (image : Image Key Body Row) : List (Operation Key Body) → Int
  | [] => minTime - 1
  | op :: tail =>
    if isPut op then max (lastTime (image op.key).record) (putFloor image tail)
    else putFloor image tail

def guards (image : Image Key Body Row) (ops : List (Operation Key Body)) : Bool :=
  ops.all (fun op => check (visible (image op.key).record) op.guard)

-- Outer none rejects preparation. Inner none is a valid, unstamped batch.
def planStamp (image : Image Key Body Row) (ops : List (Operation Key Body))
    (wall : Int) : Option (Option Int) :=
  if guards image ops then
    if ops.any isPut then (nextTime wall (putFloor image ops)).map some
    else some none
  else none

def prepare [DecidableEq Key] (index : Key → Body → List Row) (image : Image Key Body Row)
    (ops : List (Operation Key Body)) (wall : Int) : Option (Image Key Body Row) :=
  (planStamp image ops wall).map fun stamp => writes index stamp image ops

theorem putFloor_bounds_put (image : Image Key Body Row) (ops : List (Operation Key Body))
    (op : Operation Key Body) (member : op ∈ ops) (put : isPut op = true) :
    lastTime (image op.key).record ≤ putFloor image ops := by
  induction ops with
  | nil => simp at member
  | cons head tail ih =>
    rcases List.mem_cons.mp member with rfl | later
    · simp only [putFloor, put, ite_true]
      omega
    · have := ih later
      rw [putFloor]
      split <;> omega

theorem exhausted_put_rejects_batch [DecidableEq Key] (index : Key → Body → List Row)
    (image : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (op : Operation Key Body) (member : op ∈ ops) (put : isPut op = true)
    (full : lastTime (image op.key).record = maxTime) :
    prepare index image ops wall = none := by
  have calls := List.any_eq_true.mpr (show ∃ o ∈ ops, isPut o = true from ⟨op, member, put⟩)
  have := putFloor_bounds_put image ops op member put
  have exhausted : ¬ putFloor image ops < maxTime := by omega
  simp [prepare, planStamp, calls, nextTime, exhausted]

theorem no_put_needs_no_stamp (image : Image Key Body Row) (ops : List (Operation Key Body))
    (wall : Int) (ok : guards image ops = true) (noPut : ops.any isPut = false) :
    planStamp image ops wall = some none := by
  simp [planStamp, ok, noPut]

inductive Outcome
  | committed
  | notApplied
  | unknown (didCommit : Bool)

def publish (before : Image Key Body Row) (plan : Option (Image Key Body Row)) :
    Outcome → Image Key Body Row
  | .committed | .unknown true => plan.getD before
  | .notApplied | .unknown false => before

theorem rejects_entire_batch [DecidableEq Key] (index : Key → Body → List Row)
    (before : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (outcome : Outcome)
    (rejected : guards before ops = false) :
    publish before (prepare index before ops wall) outcome = before := by
  simp [prepare, planStamp, rejected]
  cases outcome with
  | unknown didCommit => cases didCommit <;> rfl
  | _ => rfl

theorem publication_has_no_partial_image (before : Image Key Body Row)
    (plan : Option (Image Key Body Row)) (outcome : Outcome) :
    publish before plan outcome = before ∨ publish before plan outcome = plan.getD before := by
  cases outcome with
  | committed => exact Or.inr rfl
  | notApplied => exact Or.inl rfl
  | unknown didCommit => cases didCommit <;> first | exact Or.inl rfl | exact Or.inr rfl

def IndexConsistent (index : Key → Body → List Row) (image : Image Key Body Row) : Prop :=
  ∀ key, (image key).entries = ((visible (image key).record).map (covering index key)).getD []

theorem applyOne_preserves_index [DecidableEq Key] (index : Key → Body → List Row)
    (stamp : Option Int) (before : Image Key Body Row) (op : Operation Key Body)
    (consistent : IndexConsistent index before) :
    IndexConsistent index (applyOne index stamp before op) := by
  intro key
  by_cases same : key = op.key
  · subst key
    simp only [applyOne, ↓reduceIte]
    unfold edit
    split <;> first | exact consistent _ | (split <;> first | rfl | exact consistent _)
  · simpa [applyOne, same] using consistent key

theorem writes_preserve_index [DecidableEq Key] (index : Key → Body → List Row)
    (stamp : Option Int) (before : Image Key Body Row) (ops : List (Operation Key Body))
    (consistent : IndexConsistent index before) :
    IndexConsistent index (writes index stamp before ops) := by
  induction ops generalizing before with
  | nil => exact consistent
  | cons op tail ih =>
    exact ih _ (applyOne_preserves_index index stamp before op consistent)

theorem prepare_preserves_index [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (consistent : IndexConsistent index before) (prepared : prepare index before ops wall = some after) :
    IndexConsistent index after := by
  obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
  exact writes_preserve_index index stamp before ops consistent

theorem untouched_document [DecidableEq Key] (index : Key → Body → List Row)
    (stamp : Option Int) (before : Image Key Body Row) (ops : List (Operation Key Body)) (key : Key)
    (untouched : ∀ op ∈ ops, key ≠ op.key) :
    writes index stamp before ops key = before key := by
  induction ops generalizing before with
  | nil => rfl
  | cons op tail ih =>
    change writes index stamp (applyOne index stamp before op) tail key = _
    rw [ih _ (fun other member => untouched other (List.mem_cons_of_mem _ member))]
    simp [applyOne, untouched op List.mem_cons_self]

-- The API rejects repeated document keys before preparation.
theorem writes_at_member [DecidableEq Key] (index : Key → Body → List Row)
    (stamp : Option Int) (before : Image Key Body Row) (ops : List (Operation Key Body))
    (op : Operation Key Body) (member : op ∈ ops) (distinct : (ops.map Operation.key).Nodup) :
    writes index stamp before ops op.key = edit index stamp op (before op.key) := by
  induction ops generalizing before with
  | nil => simp at member
  | cons head tail ih =>
    change (head.key :: tail.map Operation.key).Nodup at distinct
    obtain ⟨notInTail, uniqueTail⟩ := List.nodup_cons.mp distinct
    change writes index stamp (applyOne index stamp before head) tail op.key = _
    rcases List.mem_cons.mp member with rfl | inTail
    · rw [untouched_document index stamp _ tail op.key]
      · simp [applyOne]
      · intro other contains equal
        exact notInTail (equal.symm ▸ List.mem_map_of_mem contains)
    · have ne : op.key ≠ head.key := by
        intro equal
        exact notInTail (equal ▸ List.mem_map_of_mem inTail)
      rw [ih _ inTail uniqueTail]
      simp [applyOne, ne]

theorem prepared_puts_share_fresh_stamp [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after)
    (distinct : (ops.map Operation.key).Nodup) (putBatch : ops.any isPut = true) :
    ∃ assigned, planStamp before ops wall = some (some assigned) ∧
      minTime ≤ assigned ∧ assigned ≤ maxTime ∧
      ∀ op ∈ ops, ∀ body, op.change = .put body →
        lastTime (before op.key).record < assigned ∧
        (visible (after op.key).record).map Document.updated = some assigned ∧
        lastTime (after op.key).record = assigned := by
  obtain ⟨stamp, chosen, rfl⟩ := Option.map_eq_some_iff.mp prepared
  have h := chosen
  simp only [planStamp, putBatch, ↓reduceIte] at h
  split at h
  · obtain ⟨assigned, valid, rfl⟩ := Option.map_eq_some_iff.mp h
    obtain ⟨lo, hi, fresh⟩ := nextTime_valid_and_fresh valid
    refine ⟨assigned, chosen, lo, hi, ?_⟩
    intro op member body put
    have := putFloor_bounds_put before ops op member (by simp [isPut, put])
    rw [writes_at_member index _ before ops op member distinct]
    exact ⟨by omega, by simp [edit, put, slotFor, visible], by simp [edit, put, slotFor, lastTime]⟩
  · contradiction

theorem edit_without_stamp_keeps_time (index : Key → Body → List Row)
    (op : Operation Key Body) (prior : Slot Body Row) :
    lastTime (edit index none op prior).record = lastTime prior.record := by
  cases change : op.change <;> cases h : prior.record with
  | none => simp [edit, change, h, visible]
  | some r => cases r <;> simp [edit, change, h, visible, slotFor, lastTime]

theorem prepared_without_put_keeps_times [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after) (noPut : ops.any isPut = false) :
    ∀ key, lastTime (after key).record = lastTime (before key).record := by
  obtain ⟨stamp, chosen, rfl⟩ := Option.map_eq_some_iff.mp prepared
  unfold planStamp at chosen
  split at chosen
  · simp [noPut] at chosen
    subst stamp
    rename_i valid
    clear valid noPut prepared
    intro key
    induction ops generalizing before with
    | nil => rfl
    | cons op tail ih =>
      change lastTime (writes index none (applyOne index none before op) tail key).record = _
      rw [ih]
      unfold applyOne
      split <;> first | rfl | exact edit_without_stamp_keeps_time _ _ _
  · contradiction

-- A missing Delete still checks the observed key at commit. It never creates
-- a marker for an unwritten ID or rewrites an existing marker.
theorem missing_delete_is_guarded_noop [DecidableEq Key] (index : Key → Body → List Row)
    (before : Image Key Body Row) (key : Key) (guard : Guard) (wall : Int)
    (missing : visible (before key).record = none) :
    prepare index before [⟨key, guard, .delete⟩] wall =
      if check (none : Option (Document Body)) guard then some before else none := by
  have unmodified : writes index none before [⟨key, guard, .delete⟩] = before := by
    funext k
    by_cases same : k = key
    · subst k
      simp [writes, applyOne, edit, missing]
    · simp [writes, applyOne, same]
  cases ok : check (none : Option (Document Body)) guard <;>
    simp [prepare, planStamp, guards, missing, ok, isPut, unmodified]

theorem delete_retains_last_time [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after) (distinct : (ops.map Operation.key).Nodup)
    (op : Operation Key Body) (member : op ∈ ops) (del : op.change = .delete)
    (doc : Document Body) (live : (before op.key).record = some (.live doc)) :
    (after op.key).record = some (.marker doc.updated) ∧
      visible (after op.key).record = none ∧ (after op.key).entries = [] := by
  obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
  rw [writes_at_member index _ before ops op member distinct]
  simp [edit, del, live, visible, slotFor]

theorem recreate_after_clock_rollback [DecidableEq Key] (index : Key → Body → List Row)
    (deleted : Image Key Body Row) (key : Key) (body : Body) (wall prior : Int)
    (marker : (deleted key).record = some (.marker prior))
    (rollback : minTime ≤ wall ∧ wall ≤ prior) (room : prior < maxTime) :
    ∃ after, prepare index deleted [⟨key, .exists false, .put body⟩] wall = some after ∧
      (after key).record = some (.live ⟨body, prior + 1, prior + 1⟩) ∧
      check (visible (after key).record) (.updated prior) = false := by
  have floor : max prior (minTime - 1) = prior := by omega
  have chosen : nextTime wall prior = some (prior + 1) := by
    have top : wall ≤ maxTime := by omega
    have step : max wall (prior + 1) = prior + 1 := by omega
    simp [nextTime, rollback.1, room, top, step]
  refine ⟨writes index (some (prior + 1)) deleted [⟨key, .exists false, .put body⟩], ?_, ?_⟩
  · simp [prepare, planStamp, guards, marker, check, visible, isPut, putFloor, lastTime, floor, chosen]
  · simp [writes, applyOne, edit, marker, visible, slotFor, check]
    omega

-- Wall times can decrease between any two successful Apply calls. The durable
-- bound for a key never decreases, including Deletes in a mixed Put batch.
theorem prepared_times_monotone [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after)
    (distinct : (ops.map Operation.key).Nodup) (key : Key) :
    lastTime (before key).record ≤ lastTime (after key).record := by
  by_cases used : ∃ op ∈ ops, op.key = key
  · obtain ⟨op, member, rfl⟩ := used
    cases action : op.change with
    | put body =>
      have puts : ops.any isPut = true := List.any_eq_true.mpr
        ⟨op, member, by simp [isPut, action]⟩
      obtain ⟨_, _, _, _, all⟩ :=
        prepared_puts_share_fresh_stamp index before after ops wall prepared distinct puts
      obtain ⟨_, _, eq⟩ := all op member body action
      omega
    | check =>
      obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
      rw [writes_at_member index _ before ops op member distinct]
      simp [edit, action]
    | delete =>
      obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
      rw [writes_at_member index _ before ops op member distinct]
      have eq : edit index stamp op (before op.key) = edit index none op (before op.key) := by
        simp [edit, action]
      rw [eq, edit_without_stamp_keeps_time]
      exact Int.le_refl _
  · obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
    rw [untouched_document index _ before ops key (fun op member equal => used ⟨op, member, equal.symm⟩)]
    exact Int.le_refl _

-- Only operation keys contribute to the guards. Of those, only Put targets
-- contribute to the timestamp. Covering rows and unrelated records never do.
theorem planStamp_local (a b : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (agree : ∀ op ∈ ops, (a op.key).record = (b op.key).record) :
    planStamp a ops wall = planStamp b ops wall := by
  have same : guards a ops = guards b ops ∧ putFloor a ops = putFloor b ops := by
    unfold guards
    induction ops with
    | nil => exact ⟨rfl, rfl⟩
    | cons head tail ih =>
      obtain ⟨checks, floor⟩ := ih (fun op member => agree op (List.mem_cons_of_mem _ member))
      simp only [List.all_cons, putFloor, agree head List.mem_cons_self, checks, floor, and_self]
  rw [planStamp, planStamp, same.1, same.2]

theorem writes_local [DecidableEq Key] (index : Key → Body → List Row) (stamp : Option Int)
    (a b : Image Key Body Row) (ops : List (Operation Key Body)) (key : Key)
    (equal : a key = b key) : writes index stamp a ops key = writes index stamp b ops key := by
  induction ops generalizing a b with
  | nil => exact equal
  | cons op tail ih =>
    exact ih (applyOne index stamp a op) (applyOne index stamp b op) (by simp [applyOne, equal])

def DisjointKeys (a b : List (Operation Key Body)) : Prop :=
  ∀ x ∈ a, ∀ y ∈ b, x.key ≠ y.key

theorem disjoint_plans_independent [DecidableEq Key] (index : Key → Body → List Row)
    (image : Image Key Body Row) (a b : List (Operation Key Body)) (wall : Int) (stamp : Option Int)
    (disjoint : DisjointKeys a b) :
    planStamp (writes index stamp image a) b wall = planStamp image b wall := by
  apply planStamp_local
  intro y member
  rw [untouched_document index stamp image a y.key
    (fun x contains => Ne.symm (disjoint x contains y member))]

-- The comparison includes both records and every full covering row.
theorem disjoint_writes_commute [DecidableEq Key] (index : Key → Body → List Row)
    (image : Image Key Body Row) (a b : List (Operation Key Body)) (ta tb : Option Int)
    (disjoint : DisjointKeys a b) :
    writes index tb (writes index ta image a) b = writes index ta (writes index tb image b) a := by
  funext key
  by_cases inA : ∃ x ∈ a, x.key = key
  · obtain ⟨x, contains, rfl⟩ := inA
    have outside := disjoint x contains
    rw [untouched_document index tb _ b x.key outside]
    exact writes_local index ta _ _ a x.key (untouched_document index tb image b x.key outside).symm
  · have outside : ∀ x ∈ a, key ≠ x.key := fun x member equal => inA ⟨x, member, equal.symm⟩
    rw [untouched_document index ta _ a key outside]
    exact writes_local index tb _ _ b key (untouched_document index ta image a key outside)

-- Fix each request's own wall sample. The two orders agree even on failure,
-- and the independence result above preserves each individual stamp.
theorem disjoint_apply_commutes [DecidableEq Key] (index : Key → Body → List Row)
    (image : Image Key Body Row) (a b : List (Operation Key Body)) (wa wb : Int)
    (disjoint : DisjointKeys a b) :
    (prepare index image a wa).bind (fun next => prepare index next b wb) =
    (prepare index image b wb).bind (fun next => prepare index next a wa) := by
  have reverse : DisjointKeys b a := fun y hy x hx => Ne.symm (disjoint x hx y hy)
  have ab := fun ta => disjoint_plans_independent index image a b wb ta disjoint
  have ba := fun tb => disjoint_plans_independent index image b a wa tb reverse
  unfold prepare
  cases ha : planStamp image a wa <;> cases hb : planStamp image b wb <;>
    simp only [Option.map_none, Option.map_some, Option.bind_none, Option.bind_some, ab, ba, ha, hb]
  exact congrArg some (disjoint_writes_commute index image a b _ _ disjoint)

-- A two-key reader spanning an atomic replacement can join incompatible cuts.
theorem mixed_read_is_not_a_snapshot {a₀ a₁ : A} {b₀ b₁ : B}
    (firstChanged : a₀ ≠ a₁) (secondChanged : b₁ ≠ b₀) :
    (a₀, b₁) ≠ (a₀, b₀) ∧ (a₀, b₁) ≠ (a₁, b₁) := by
  exact ⟨fun h => secondChanged (congrArg Prod.snd h), fun h => firstChanged (congrArg Prod.fst h)⟩

abbrev Versioned (Revision Value : Type) := Option (Revision × Value)

structure Observations (Key Body Revision : Type) where
  records : Key → Versioned Revision (Stored Body)

def sameRevision [DecidableEq Revision] (observed live : Versioned Revision Value) : Bool :=
  decide (observed.map Prod.fst = live.map Prod.fst)

-- Within the running Keyspace incarnation an equal revision identifies the same value.
def RevisionSound (observed live : Versioned Revision Value) : Prop :=
  ∀ r x y, observed = some (r, x) → live = some (r, y) → x = y

theorem matched_observation [DecidableEq Revision] (observed live : Versioned Revision Value)
    (sound : RevisionSound observed live) (matched : sameRevision observed live = true) :
    observed.map Prod.snd = live.map Prod.snd := by
  cases observed with
  | none => cases live <;> simp_all [sameRevision]
  | some observed =>
    cases live with
    | none => simp [sameRevision] at matched
    | some live =>
      obtain ⟨r, x⟩ := observed
      obtain ⟨s, y⟩ := live
      simp [sameRevision] at matched
      subst s
      simpa using sound r x y rfl rfl

def validateRevisions [DecidableEq Revision] (observed live : Observations Key Body Revision)
    (ops : List (Operation Key Body)) : Bool :=
  ops.all fun op => sameRevision (observed.records op.key) (live.records op.key)

theorem validated_reads_agree_at_commit [DecidableEq Revision]
    (observed live : Observations Key Body Revision) (ops : List (Operation Key Body))
    (sound : ∀ op ∈ ops, RevisionSound (observed.records op.key) (live.records op.key))
    (matched : validateRevisions observed live ops = true) :
    ∀ op ∈ ops, (observed.records op.key).map Prod.snd = (live.records op.key).map Prod.snd := by
  intro op member
  exact matched_observation _ _ (sound op member) (List.all_eq_true.mp matched op member)

-- Revision validation covers the marker even though it is logically absent.
-- A changed revision on a Check, Delete or Put invalidates the entire plan.
theorem stale_revision_rejects_preparation [DecidableEq Revision]
    (observed live : Observations Key Body Revision) (ops : List (Operation Key Body))
    (op : Operation Key Body) (member : op ∈ ops)
    (stale : (observed.records op.key).map Prod.fst ≠ (live.records op.key).map Prod.fst) :
    validateRevisions observed live ops = false := by
  cases h : validateRevisions observed live ops with
  | false => rfl
  | true =>
    have accepted := List.all_eq_true.mp h op member
    simp [sameRevision, stale] at accepted

def fromReads (index : Key → Body → List Row) (reads : Observations Key Body Revision) :
    Image Key Body Row :=
  fun key => slotFor index key ((reads.records key).map Prod.snd)

-- The prepared delta replaces only its target slots in the live image.
-- Revision checks make even a mix of reads at different cuts equivalent
-- to planning again at the commit point with the same wall sample.
def mergePlan [DecidableEq Key] (index : Key → Body → List Row)
    (observed live : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int) :
    Option (Image Key Body Row) :=
  (prepare index observed ops wall).map fun planned key =>
    if ops.any (fun op => decide (op.key = key)) then planned key else live key

theorem validated_plan_matches_live [DecidableEq Key] [DecidableEq Revision]
    (index : Key → Body → List Row) (observed live : Observations Key Body Revision)
    (ops : List (Operation Key Body)) (wall : Int)
    (sound : ∀ op ∈ ops, RevisionSound (observed.records op.key) (live.records op.key))
    (matched : validateRevisions observed live ops = true) :
    mergePlan index (fromReads index observed) (fromReads index live) ops wall =
      prepare index (fromReads index live) ops wall := by
  have agree := validated_reads_agree_at_commit observed live ops sound matched
  have slots : ∀ op ∈ ops, fromReads index observed op.key = fromReads index live op.key := by
    intro op member
    simp only [fromReads, agree op member]
  have stamp := planStamp_local (fromReads index observed) (fromReads index live) ops wall
    (fun op member => congrArg Slot.record (slots op member))
  unfold mergePlan prepare
  rw [stamp]
  cases planStamp (fromReads index live) ops wall with
  | none => rfl
  | some assigned =>
    apply congrArg some
    funext key
    simp only [List.any_eq_true, decide_eq_true_eq]
    split
    · rename_i member
      obtain ⟨op, contains, rfl⟩ := member
      exact writes_local index assigned _ _ ops op.key (slots op contains)
    · rename_i missing
      exact (untouched_document index assigned _ ops key
        (fun op contains eq => missing ⟨op, contains, eq.symm⟩)).symm

structure RequestSize where
  checks : Nat
  mutations : Nat
  wireBytes : Nat
  largestKey : Nat
  largestValue : Nat

def RequestSize.fits (size : RequestSize) : Prop :=
  size.checks + size.mutations ≤ 128 ∧ size.wireBytes ≤ 4 * 1024 * 1024 ∧
    size.largestKey ≤ 16 * 1024 ∧ size.largestValue ≤ 512 * 1024

instance (size : RequestSize) : Decidable size.fits := by
  unfold RequestSize.fits
  infer_instance

def admit (matched : Bool) (size : RequestSize) (plan : Option (Image Key Body Row)) :
    Option (Image Key Body Row) :=
  if matched = true ∧ size.fits then plan else none

theorem admitted_request_is_checked_and_bounded (matched : Bool) (size : RequestSize)
    (plan : Option (Image Key Body Row)) (after : Image Key Body Row)
    (accepted : admit matched size plan = some after) :
    matched = true ∧ size.fits ∧ plan = some after := by
  unfold admit at accepted
  split at accepted
  · rename_i checks
    exact ⟨checks.1, checks.2, accepted⟩
  · contradiction

theorem stale_or_oversized_request_cannot_publish (before : Image Key Body Row)
    (plan : Option (Image Key Body Row)) (outcome : Outcome) (matched : Bool) (size : RequestSize)
    (rejected : matched = false ∨ ¬ size.fits) :
    publish before (admit matched size plan) outcome = before := by
  have empty : admit matched size plan = none := by
    rcases rejected with stale | tooLarge <;> simp [admit, *]
  rw [empty]
  exact (publication_has_no_partial_image before none outcome).elim id id

theorem stale_revision_cannot_publish [DecidableEq Key] [DecidableEq Revision]
    (index : Key → Body → List Row) (observed live : Observations Key Body Revision)
    (ops : List (Operation Key Body)) (wall : Int) (outcome : Outcome) (size : RequestSize)
    (op : Operation Key Body) (member : op ∈ ops)
    (stale : (observed.records op.key).map Prod.fst ≠ (live.records op.key).map Prod.fst) :
    publish (fromReads index live)
      (admit (validateRevisions observed live ops) size
        (mergePlan index (fromReads index observed) (fromReads index live) ops wall)) outcome =
      fromReads index live := by
  exact stale_or_oversized_request_cannot_publish _ _ _ _ _
    (Or.inl (stale_revision_rejects_preparation observed live ops op member stale))

theorem guarded_publication_preserves_covering_rows [DecidableEq Key]
    (index : Key → Body → List Row) (before : Image Key Body Row)
    (ops : List (Operation Key Body)) (wall : Int) (matched : Bool) (size : RequestSize)
    (outcome : Outcome) (consistent : IndexConsistent index before) :
    IndexConsistent index (publish before (admit matched size (prepare index before ops wall)) outcome) := by
  rcases publication_has_no_partial_image before (admit matched size (prepare index before ops wall)) outcome with unchanged | planned
  · rw [unchanged]
    exact consistent
  · rw [planned]
    cases h : admit matched size (prepare index before ops wall) with
    | none => exact consistent
    | some after =>
      exact prepare_preserves_index index before after ops wall consistent
        (admitted_request_is_checked_and_bounded matched size _ _ h).2.2

def canRetryAfter : Outcome → Bool
  | .notApplied => true
  | _ => false

theorem never_retry_unknown (didCommit : Bool) : canRetryAfter (.unknown didCommit) = false := rfl

-- A physical covering key includes both the document owner and index tuple.
-- Count the document guard separately from its optional document mutation.
inductive PhysicalKey (Key Row : Type)
  | document (key : Key)
  | cover (key : Key) (row : Row)

def PhysicalKey.owner : PhysicalKey Key Row → Key
  | .document key | .cover key _ => key

def accesses [DecidableEq Row] (index : Key → Body → List Row) (before : Image Key Body Row)
    (op : Operation Key Body) : List (PhysicalKey Key Row) :=
  let current := visible (before op.key).record
  let old := (current.map fun doc => index op.key doc.body).getD []
  let doc := PhysicalKey.document (Row := Row) op.key
  doc :: match op.change with
    | .check => []
    | .delete =>
      if current.isSome then doc :: old.map (.cover op.key) else []
    | .put body =>
      let fresh := index op.key body
      let removed := old.filter fun row => !fresh.contains row
      doc :: (removed ++ fresh).map (.cover op.key)

/- #85. Each cache hit supplies an immutable record and its confirmed revision
in this Keyspace incarnation. A miss carries no evidence of absence. The
resolver represents deterministic mask merging and validation of
the fixed input against the touched records in order. None requests a fresh
read of the entire batch and never reports a user error. -/
def planningRows (source : Observations Key Body Revision) (keys : List Key) :=
  keys.map fun key => (source.records key).map Prod.snd

def cacheCandidate [DecidableEq Key] (index : Key → Body → List Row)
    (cache : Observations Key Body Revision) (keys : List Key)
    (resolve : List (Option (Stored Body)) → Option (List (Operation Key Body)))
    (wall : Int) (size : RequestSize) (attempt : Nat) : Option (List (Operation Key Body)) :=
  if attempt = 0 ∧ keys.all (fun key => (cache.records key).isSome) ∧ size.fits then
    (resolve (planningRows cache keys)).filter fun ops =>
      decide (ops.map Operation.key = keys) && (planStamp (fromReads index cache) ops wall).isSome
  else none

theorem cache_bypassed [DecidableEq Key] (index : Key → Body → List Row)
    (cache : Observations Key Body Revision) (keys : List Key)
    (resolve : List (Option (Stored Body)) → Option (List (Operation Key Body)))
    (wall : Int) (size : RequestSize) (attempt : Nat)
    (reason : attempt ≠ 0 ∨ (∃ k ∈ keys, cache.records k = none) ∨
      ¬size.fits ∨ resolve (planningRows cache keys) = none ∨
      ∃ ops, resolve (planningRows cache keys) = some ops ∧
        planStamp (fromReads index cache) ops wall = none) :
    cacheCandidate index cache keys resolve wall size attempt = none := by
  rcases reason with retry | ⟨k, member, miss⟩ | large | failed | ⟨ops, found, rejected⟩
  · simp [cacheCandidate, retry]
  · have partialHit : keys.all (fun key => (cache.records key).isSome) = false := by
      exact List.all_eq_false.mpr ⟨k, member, by simp [miss]⟩
    simp [cacheCandidate, partialHit]
  · simp [cacheCandidate, large]
  · simp [cacheCandidate, failed]
  · simp [cacheCandidate, found, rejected]

-- The resolved operations themselves can depend on prior documents. Show
-- that a validated hit reproduces even the patch inputs, stamp and physical
-- index edits, without any agreement about unrelated records.
theorem cached_plan_refines_fresh [DecidableEq Key] [DecidableEq Row] [DecidableEq Revision]
    (index : Key → Body → List Row) (cache live : Observations Key Body Revision)
    (keys : List Key)
    (resolve : List (Option (Stored Body)) → Option (List (Operation Key Body)))
    (wall : Int) (size : RequestSize) (attempt : Nat) (ops : List (Operation Key Body))
    (candidate : cacheCandidate index cache keys resolve wall size attempt = some ops)
    (sound : ∀ key ∈ keys, RevisionSound (cache.records key) (live.records key))
    (matched : validateRevisions cache live ops = true) :
    resolve (planningRows live keys) = some ops ∧
    planStamp (fromReads index cache) ops wall = planStamp (fromReads index live) ops wall ∧
    ops.map (accesses index (fromReads index cache)) = ops.map (accesses index (fromReads index live)) ∧
    admit (validateRevisions cache live ops) size
      (mergePlan index (fromReads index cache) (fromReads index live) ops wall) =
        prepare index (fromReads index live) ops wall := by
  unfold cacheCandidate at candidate
  split at candidate
  case isFalse => contradiction
  rename_i allowed
  have fits := allowed.2.2
  simp [Option.filter_eq_some_iff] at candidate
  obtain ⟨resolved, shape, _⟩ := candidate
  subst keys
  have localSound := fun (op : Operation Key Body) (member : op ∈ ops) =>
    sound op.key (List.mem_map_of_mem member)
  have agree := validated_reads_agree_at_commit cache live ops localSound matched
  have same : planningRows cache (ops.map Operation.key) = planningRows live (ops.map Operation.key) := by
    simp only [planningRows, List.map_map]
    exact List.map_congr_left agree
  have record : ∀ op ∈ ops, (fromReads index cache op.key).record = (fromReads index live op.key).record :=
    fun op member => agree op member
  refine ⟨same ▸ resolved, planStamp_local _ _ ops wall record, List.map_congr_left ?_, ?_⟩
  · intro op member
    simp only [accesses, record op member]
  · rw [validated_plan_matches_live index cache live ops wall localSound matched]
    simp [admit, matched, fits]

theorem all_accesses_owned [DecidableEq Row] (index : Key → Body → List Row)
    (before : Image Key Body Row) (op : Operation Key Body) (physical : PhysicalKey Key Row)
    (used : physical ∈ accesses index before op) : physical.owner = op.key := by
  have cases : physical = .document op.key ∨ ∃ row, physical = .cover op.key row := by
    cases h : op.change <;> simp [accesses, h] at used <;> grind
  rcases cases with rfl | ⟨_, rfl⟩ <;> rfl

theorem disjoint_physical_accesses [DecidableEq Row] (index : Key → Body → List Row)
    (left right : Image Key Body Row) (a b : List (Operation Key Body)) (separate : DisjointKeys a b)
    (key : PhysicalKey Key Row) (inA : key ∈ a.flatMap (accesses index left)) :
    key ∉ b.flatMap (accesses index right) := by
  intro inB
  obtain ⟨x, hx, ux⟩ := List.mem_flatMap.mp inA
  obtain ⟨y, hy, uy⟩ := List.mem_flatMap.mp inB
  exact separate x hx y hy
    ((all_accesses_owned index left x key ux).symm.trans (all_accesses_owned index right y key uy))

theorem unindexed_put_one_key [DecidableEq Row] (index : Key → Body → List Row)
    (before : Image Key Body Row) (key : Key) (guard : Guard) (body : Body)
    (unindexed : ∀ value, index key value = []) :
    accesses index before ⟨key, guard, .put body⟩ = [.document key, .document key] := by
  cases h : visible (before key).record <;> simp [accesses, h, unindexed]

theorem missing_delete_only_checks [DecidableEq Row] (index : Key → Body → List Row)
    (before : Image Key Body Row) (key : Key) (guard : Guard)
    (missing : visible (before key).record = none) :
    accesses index before ⟨key, guard, .delete⟩ = [.document key] := by
  simp [accesses, missing]

-- Each Put guards and writes the document. Each eligible index adds one covering Put;
-- a changed tuple adds one Delete as well. The time is part of the document.
def indexedPutEntries (docs indexes tombstonesPerDoc : Nat) : Nat :=
  docs * (2 + indexes + tombstonesPerDoc)

theorem four_index_budget_boundary :
    indexedPutEntries 21 4 0 = 126 ∧ 128 < indexedPutEntries 22 4 0 ∧
      128 < indexedPutEntries 21 4 4 := by decide

theorem covering_values_alone_can_exceed_wire_budget :
    indexedPutEntries 10 1 0 ≤ 128 ∧ 4 * 1024 * 1024 < 10 * 2 * (220 * 1024) := by decide

inductive RangePlan where
  | invalid
  | empty
  | scan
  deriving DecidableEq

-- Integers represent positions in the canonical scalar order. Validation of
-- types, token syntax, and token scope is supplied by the caller.
def inHalfOpenRange (lower upper position : Int) : Bool :=
  decide (lower ≤ position ∧ position < upper)

def planRange (valid : Bool) (lower upper : Int) (cursor : Option Int) : RangePlan :=
  if valid && decide (lower ≤ upper) && (cursor.all (inHalfOpenRange lower upper)) then
    if lower = upper then .empty else .scan
  else .invalid

theorem equal_range_matches_no_value (bound position : Int) :
    inHalfOpenRange bound bound position = false := by
  have impossible : ¬ (bound ≤ position ∧ position < bound) := by omega
  simp [inHalfOpenRange, impossible]

theorem equal_range_is_empty_without_cursor (bound : Int) :
    planRange true bound bound none = .empty := by
  simp [planRange]

theorem equal_range_rejects_cursor (bound cursor : Int) :
    planRange true bound bound (some cursor) = .invalid := by
  simp [planRange, equal_range_matches_no_value]

theorem forward_range_without_cursor_scans (lower upper : Int) (ordered : lower < upper) :
    planRange true lower upper none = .scan := by
  have valid : lower ≤ upper := by omega
  have distinct : lower ≠ upper := by omega
  simp [planRange, valid, distinct]

theorem reversed_range_is_invalid (lower upper : Int) (cursor : Option Int)
    (reversed : upper < lower) :
    planRange true lower upper cursor = .invalid := by
  have invalid : ¬ lower ≤ upper := by omega
  simp [planRange, invalid]

theorem invalid_range_input_is_not_empty (lower upper : Int) (cursor : Option Int) :
    planRange false lower upper cursor = .invalid := by
  simp [planRange]

-- A series contains only observations within the measurement window, in time
-- order. Compare only observed pairs; do not assume an initial value of zero.
def samplesContinuous (step : Int → Int → Bool) : List Int → Bool
  | [] | [_] => true
  | first :: second :: rest => step first second && samplesContinuous step (second :: rest)

theorem bad_observed_step_rejects_series (step : Int → Int → Bool)
    (earlier later : List Int) (before after : Int) (bad : step before after = false) :
    samplesContinuous step (earlier ++ before :: after :: later) = false := by
  induction earlier with
  | nil => simp [samplesContinuous, bad]
  | cons first earlier ih =>
    cases earlier with
    | nil => simp [samplesContinuous, bad]
    | cons second earlier =>
      simp only [List.cons_append] at *
      simp [samplesContinuous, ih]

def captureContinuous (counters : List (List Int)) (processStarts : List Int) : Bool :=
  (counters.all (samplesContinuous (fun before after => decide (before ≤ after)))) &&
    samplesContinuous (fun before after => decide (before = after)) processStarts

theorem observed_counter_decrease_rejects_capture (counters : List (List Int))
    (processStarts earlier later : List Int) (before after : Int)
    (member : earlier ++ before :: after :: later ∈ counters) (decrease : after < before) :
    captureContinuous counters processStarts = false := by
  have invalid : ¬ before ≤ after := by omega
  have rejected := bad_observed_step_rejects_series
    (fun previous next => decide (previous ≤ next)) earlier later before after (by simp [invalid])
  cases h : captureContinuous counters processStarts with
  | false => rfl
  | true =>
    simp [captureContinuous] at h
    have continuous := h.1 _ member
    rw [rejected] at continuous
    contradiction

theorem observed_process_start_change_rejects_capture (counters : List (List Int))
    (earlier later : List Int) (before after : Int) (changed : before ≠ after) :
    captureContinuous counters (earlier ++ before :: after :: later) = false := by
  have rejected := bad_observed_step_rejects_series
    (fun previous next => decide (previous = next)) earlier later before after (by simp [changed])
  simp [captureContinuous, rejected]

theorem first_observation_of_new_counter_is_not_a_reset (counters : List (List Int))
    (processStarts : List Int) (first : Int) :
    captureContinuous ([first] :: counters) processStarts = captureContinuous counters processStarts := by
  simp [captureContinuous, samplesContinuous]

end Flashlight
