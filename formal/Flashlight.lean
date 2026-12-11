import Std

namespace Flashlight

def minTime : Int := -62135596800000000
def maxTime : Int := 253402300799999999

def nextTime (wall highWater : Int) : Option Int :=
  if minTime ≤ wall ∧ wall ≤ maxTime ∧ highWater < maxTime then
    some (max wall (highWater + 1))
  else none

theorem nextTime_valid_and_fresh {wall highWater assigned : Int}
    (h : nextTime wall highWater = some assigned) :
    minTime ≤ assigned ∧ assigned ≤ maxTime ∧ highWater < assigned := by
  unfold nextTime at h
  split at h
  · rename_i bounds
    have hwall := bounds.1
    have hmax := bounds.2.1
    have hroom := bounds.2.2
    have ht := Option.some.inj h
    omega
  · contradiction

theorem nextTime_exhausted (wall : Int) : nextTime wall maxTime = none := by
  simp [nextTime]

structure Document (Body : Type) where
  body : Body
  created : Int
  updated : Int

structure Image (Key Body Row : Type) where
  documents : Key → Option (Document Body)
  entries : Key → List (Row × Document Body)
  highWater : Int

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

def setAt [DecidableEq Key] (get : Key → Value) (key : Key) (value : Value) : Key → Value :=
  fun other => if other = key then value else get other

def covering (index : Key → Body → List Row) (key : Key) (doc : Document Body) :
    List (Row × Document Body) :=
  (index key doc.body).map (fun row => (row, doc))

def applyOne [DecidableEq Key] (index : Key → Body → List Row) (assigned : Int)
    (image : Image Key Body Row) (op : Operation Key Body) : Image Key Body Row :=
  match op.change with
  | .check => image
  | .delete =>
    { image with
      documents := setAt image.documents op.key none
      entries := setAt image.entries op.key [] }
  | .put body =>
    let created := ((image.documents op.key).map Document.created).getD assigned
    let doc := ⟨body, created, assigned⟩
    { image with
      documents := setAt image.documents op.key (some doc)
      entries := setAt image.entries op.key (covering index op.key doc) }

def writes [DecidableEq Key] (index : Key → Body → List Row) (assigned : Int)
    (image : Image Key Body Row) (ops : List (Operation Key Body)) : Image Key Body Row :=
  ops.foldl (applyOne index assigned) image

def prepare [DecidableEq Key] (index : Key → Body → List Row) (image : Image Key Body Row)
    (ops : List (Operation Key Body)) (wall : Int) : Option (Image Key Body Row) :=
  if ops.all (fun op => check (image.documents op.key) op.guard) then
    if ops.any isPut then
      (nextTime wall image.highWater).map fun assigned =>
        { writes index assigned image ops with highWater := assigned }
    else some (writes index image.highWater image ops)
  else none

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
    (rejected : ops.all (fun op => check (before.documents op.key) op.guard) = false) :
    publish before (prepare index before ops wall) outcome = before := by
  simp [prepare, rejected]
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
  ∀ key, image.entries key = ((image.documents key).map (covering index key)).getD []

theorem applyOne_preserves_index [DecidableEq Key] (index : Key → Body → List Row)
    (assigned : Int) (before : Image Key Body Row) (op : Operation Key Body)
    (consistent : IndexConsistent index before) : IndexConsistent index (applyOne index assigned before op) := by
  intro key
  cases change : op.change <;>
    by_cases same : key = op.key <;>
    simp [applyOne, change, setAt, same] <;> exact consistent _

theorem writes_preserve_index [DecidableEq Key] (index : Key → Body → List Row)
    (assigned : Int) (before : Image Key Body Row) (ops : List (Operation Key Body))
    (consistent : IndexConsistent index before) : IndexConsistent index (writes index assigned before ops) := by
  induction ops generalizing before with
  | nil => exact consistent
  | cons op tail ih =>
    exact ih _ (applyOne_preserves_index index assigned before op consistent)

theorem prepare_preserves_index [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (consistent : IndexConsistent index before) (prepared : prepare index before ops wall = some after) :
    IndexConsistent index after := by
  unfold prepare at prepared
  split at prepared
  · split at prepared
    · cases h : nextTime wall before.highWater with
      | none => simp [h] at prepared
      | some assigned =>
        simp only [h, Option.map_some, Option.some.injEq] at prepared
        rw [← prepared]
        exact writes_preserve_index index assigned before ops consistent
    · rw [← Option.some.inj prepared]
      exact writes_preserve_index index before.highWater before ops consistent
  · contradiction

theorem untouched_document [DecidableEq Key] (index : Key → Body → List Row)
    (assigned : Int) (before : Image Key Body Row) (ops : List (Operation Key Body)) (key : Key)
    (untouched : ∀ op ∈ ops, key ≠ op.key) :
    (writes index assigned before ops).documents key = before.documents key := by
  induction ops generalizing before with
  | nil => rfl
  | cons op tail ih =>
    change (writes index assigned (applyOne index assigned before op) tail).documents key = _
    rw [ih _ (fun other member => untouched other (List.mem_cons_of_mem _ member))]
    have other := untouched op List.mem_cons_self
    cases change : op.change <;> simp [applyOne, change, setAt, other]

theorem put_uses_assigned_time [DecidableEq Key] (index : Key → Body → List Row)
    (assigned : Int) (before : Image Key Body Row) (ops : List (Operation Key Body))
    (op : Operation Key Body) (body : Body) (put : op.change = .put body)
    (member : op ∈ ops) (distinct : (ops.map Operation.key).Nodup) :
    ((writes index assigned before ops).documents op.key).map Document.updated = some assigned := by
  induction ops generalizing before with
  | nil => simp at member
  | cons head tail ih =>
    change (head.key :: tail.map Operation.key).Nodup at distinct
    have ⟨notInTail, uniqueTail⟩ := List.nodup_cons.mp distinct
    change ((writes index assigned (applyOne index assigned before head) tail).documents op.key).map _ = _
    rcases List.mem_cons.mp member with rfl | inTail
    · rw [untouched_document index assigned _ tail op.key]
      · simp [applyOne, put, setAt]
      · intro other contains equal
        exact notInTail (equal.symm ▸ List.mem_map_of_mem contains)
    · exact ih _ inTail uniqueTail

theorem writes_preserve_clock [DecidableEq Key] (index : Key → Body → List Row)
    (assigned : Int) (before : Image Key Body Row) (ops : List (Operation Key Body)) :
    (writes index assigned before ops).highWater = before.highWater := by
  induction ops generalizing before with
  | nil => rfl
  | cons op tail ih =>
    change (writes index assigned (applyOne index assigned before op) tail).highWater = _
    rw [ih]
    cases change : op.change <;> simp [applyOne, change]

theorem prepared_puts_share_fresh_clock [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after)
    (distinct : (ops.map Operation.key).Nodup) (putBatch : ops.any isPut = true) :
    (minTime ≤ after.highWater ∧ after.highWater ≤ maxTime ∧ before.highWater < after.highWater) ∧
    ∀ op ∈ ops, ∀ body, op.change = .put body →
      (after.documents op.key).map Document.updated = some after.highWater := by
  unfold prepare at prepared
  split at prepared
  · cases h : nextTime wall before.highWater with
    | none => simp [h] at prepared
    | some assigned =>
      simp only [h, Option.map_some, Option.some.injEq] at prepared
      rw [← prepared]
      exact ⟨nextTime_valid_and_fresh h,
        fun op member body put => put_uses_assigned_time index assigned before ops op body put member distinct⟩
  · contradiction

theorem prepared_without_put_keeps_clock [DecidableEq Key] (index : Key → Body → List Row)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after) (noPut : ops.any isPut = false) :
    after.highWater = before.highWater := by
  unfold prepare at prepared
  split at prepared
  · simp only [noPut, Bool.false_eq_true, ite_false, Option.some.injEq] at prepared
    rw [← prepared]
    exact writes_preserve_clock index before.highWater before ops
  · contradiction

-- A two-key reader spanning an atomic replacement can join incompatible cuts.
theorem mixed_read_is_not_a_snapshot {a₀ a₁ : A} {b₀ b₁ : B}
    (firstChanged : a₀ ≠ a₁) (secondChanged : b₁ ≠ b₀) :
    (a₀, b₁) ≠ (a₀, b₀) ∧ (a₀, b₁) ≠ (a₁, b₁) := by
  exact ⟨fun h => secondChanged (congrArg Prod.snd h), fun h => firstChanged (congrArg Prod.fst h)⟩

abbrev Versioned (Revision Value : Type) := Option (Revision × Value)

structure Observations (Key Body Revision : Type) where
  documents : Key → Versioned Revision (Document Body)
  clock : Versioned Revision Int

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
  (ops.all fun op => sameRevision (observed.documents op.key) (live.documents op.key)) &&
    (!ops.any isPut || sameRevision observed.clock live.clock)

theorem validated_reads_agree_at_commit [DecidableEq Revision]
    (observed live : Observations Key Body Revision) (ops : List (Operation Key Body))
    (documentsSound : ∀ key, RevisionSound (observed.documents key) (live.documents key))
    (clockSound : RevisionSound observed.clock live.clock)
    (matched : validateRevisions observed live ops = true) :
    (∀ op ∈ ops, (observed.documents op.key).map Prod.snd = (live.documents op.key).map Prod.snd) ∧
      (ops.any isPut = true → observed.clock.map Prod.snd = live.clock.map Prod.snd) := by
  have both :
      (ops.all fun op => sameRevision (observed.documents op.key) (live.documents op.key)) = true ∧
        (!ops.any isPut || sameRevision observed.clock live.clock) = true := by
    simpa [validateRevisions] using matched
  constructor
  · intro op member
    exact matched_observation _ _ (documentsSound op.key) (List.all_eq_true.mp both.1 op member)
  · intro put
    have clockMatched : sameRevision observed.clock live.clock = true := by
      simpa [put] using both.2
    exact matched_observation _ _ clockSound clockMatched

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

-- Each Put guards and writes the document. Each eligible index adds one covering Put;
-- a changed tuple adds one Delete as well. A Put batch guards and writes the clock.
def indexedPutEntries (docs indexes tombstonesPerDoc : Nat) : Nat :=
  docs * (2 + indexes + tombstonesPerDoc) + 2

theorem four_index_budget_boundary :
    indexedPutEntries 21 4 0 = 128 ∧ 128 < indexedPutEntries 22 4 0 ∧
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
