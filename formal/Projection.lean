import Flashlight

namespace Flashlight.Projection

/-!
Counterexamples. The source is the primary record, a lane contains changes for
one key, and the shadow is the last projected live document. A successful Put
has already passed validation. These failures require only a single key.
-/

inductive Notice
  | put
  | delete
  deriving DecidableEq

def notice (before : Option (Stored Body)) : Change Body → Option Notice
  | .put _ => some .put
  | .delete => if (visible before).isSome then some .delete else none
  | .check => none

-- A crash between a successful source transaction and standalone Publish.
theorem separate_publish_loses_change [DecidableEq Key] (k : Key) (body : Body)
    (index : Key → Body → List Row) :
    let before := fun _ : Key => slotFor index k none
    let after := publish before (prepare index before [⟨k, .any, .put body⟩] 0) .committed
    (visible (after k).record).isSome ∧
    ([] : List Notice) ≠ (notice (before k).record (.put body)).toList := by
  simp [publish, prepare, planStamp, guards, check, isPut, nextTime, putFloor, writes,
    applyOne, edit, slotFor, lastTime, minTime, maxTime, visible, notice]

-- A row identifies an index and full tuple. Only some asynchronous
-- indexes materialize counts. Disabled counts remain logically zero.
structure Definition (Key Body Row : Type) where
  includes : Key → Body → Row → Bool
  counted : Row → Bool

-- A new membership contributes once, including after a lost ACK.
def contribution (eligible : Definition Key Body Row) (key : Key) (row : Row)
    (doc : Option (Document Body)) : Int :=
  if eligible.counted row && doc.any (fun d => eligible.includes key d.body row) then 1 else 0

theorem replaying_increment_overcounts (eligible : Definition Key Body Row)
    (key : Key) (row : Row) (doc : Document Body) (counts : eligible.counted row)
    (member : eligible.includes key doc.body row) :
    let added := contribution eligible key row (some doc)
    added + added ≠ added := by
  simp [contribution, counts, member]

-- Deletion retains the previous update time. Ordering by timestamp with
-- a non-strict comparison can therefore resurrect a stale live event.
theorem stale_put_after_delete (doc : Document Body) :
    lastTime (some (.live doc)) ≥ lastTime (some (Stored.marker (Body := Body) doc.updated)) ∧
    some doc ≠ visible (some (.marker doc.updated)) := by
  simp [lastTime, visible]

/-!
Rows include the projection identifier and full encoded tuple. Eligibility is
false on missing or unsupported tuples. Counts are decoded into mathematical
integers with zero represented by absence. A failed encoding or size admission
never commits. Only the two changed memberships of a move need counter guards.
-/

def adjust (observed old fresh : Int) : Int :=
  if old = fresh then observed else observed - old + fresh

theorem replacement_cancels_intermediate (n old first final : Int) :
    adjust (adjust n old first) first final = adjust n old final := by
  unfold adjust
  split <;> split <;> split <;> omega

-- Both workers read the same counter before adding different documents.
-- The second stale overwrite loses the first contribution.
theorem unguarded_counter_loses_increment (old : Int) :
    adjust old 0 1 ≠ adjust (adjust old 0 1) 0 1 := by
  simp [adjust]
  omega

/-!
An explicit publication belongs to one primary mutation. The model projects
a transaction onto each ordering lane independently. Hitch atomically retains
these obligations with the primary decision, including on a lost reply. There
is no order between lanes. Internal projection writes have no Operation.
-/

variable [DecidableEq Key]

def lane (enabled : Key → Bool) (before : Image Key Body Row) (k : Key) :
    List (Operation Key Body) → List Notice
  | [] => []
  | op :: tail =>
    let rest := lane enabled before k tail
    if k = op.key ∧ enabled k then (notice (before k).record op.change).toList ++ rest
    else rest

theorem lane_outside (enabled : Key → Bool) (before : Image Key Body Row)
    (k : Key) (ops : List (Operation Key Body)) (outside : ∀ op ∈ ops, k ≠ op.key) :
    lane enabled before k ops = [] := by
  induction ops with
  | nil => rfl
  | cons op tail ih =>
    simp [lane, outside op List.mem_cons_self, ih (fun x hx => outside x (List.mem_cons_of_mem _ hx))]

theorem lane_member (enabled : Key → Bool) (before : Image Key Body Row)
    (ops : List (Operation Key Body)) (distinct : (ops.map Operation.key).Nodup)
    (op : Operation Key Body) (member : op ∈ ops) :
    lane enabled before op.key ops =
      if enabled op.key then (notice (before op.key).record op.change).toList else [] := by
  induction ops with
  | nil => simp at member
  | cons head tail ih =>
    obtain ⟨unique, rest⟩ := List.nodup_cons.mp (List.map_cons ▸ distinct)
    rcases List.mem_cons.mp member with rfl | later
    · have outside : ∀ x ∈ tail, op.key ≠ x.key := by
        intro x hx eq
        exact unique (eq.symm ▸ List.mem_map_of_mem hx)
      simp [lane, lane_outside enabled before op.key tail outside]
    · have ne : op.key ≠ head.key := by
        intro eq
        exact unique (eq ▸ List.mem_map_of_mem later)
      simp [lane, ne, ih rest later]

def tookEffect : Outcome → Bool
  | .committed | .unknown true => true
  | .notApplied | .unknown false => false

def obligations (enabled : Key → Bool) (before : Image Key Body Row)
    (ops : List (Operation Key Body)) (plan : Option (Image Key Body Row))
    (outcome : Outcome) (k : Key) : List Notice :=
  if plan.isSome && tookEffect outcome then lane enabled before k ops else []

theorem no_effect_no_notice (enabled : Key → Bool) (before : Image Key Body Row)
    (ops : List (Operation Key Body)) (plan : Option (Image Key Body Row))
    (outcome : Outcome) (k : Key) (failed : plan = none ∨ tookEffect outcome = false) :
    publish before plan outcome = before ∧ obligations enabled before ops plan outcome k = [] := by
  cases outcome with
  | unknown committed => cases committed <;> simp_all [publish, tookEffect, obligations]
  | _ => simp_all [publish, tookEffect, obligations]

-- The actual mutation is characterized by a change to the primary, not
-- by a change to its index rows or its timestamp alone.
theorem exactly_one_per_change (index : Key → Body → List Row) (enabled : Key → Bool)
    (before after : Image Key Body Row) (ops : List (Operation Key Body)) (wall : Int)
    (prepared : prepare index before ops wall = some after)
    (distinct : (ops.map Operation.key).Nodup) (outcome : Outcome)
    (committed : tookEffect outcome = true) (k : Key) :
    let events := obligations enabled before ops (some after) outcome k
    events.length ≤ 1 ∧
      (events.length = 1 ↔ enabled k ∧ (after k).record ≠ (before k).record) := by
  simp only [obligations, Option.isSome_some, committed, Bool.and_self, ↓reduceIte]
  by_cases used : ∃ op ∈ ops, op.key = k
  · obtain ⟨op, member, rfl⟩ := used
    rw [lane_member enabled before ops distinct op member]
    cases act : op.change with
    | put body =>
      have puts : ops.any isPut = true := List.any_eq_true.mpr
        ⟨op, member, by simp [isPut, act]⟩
      obtain ⟨_, _, _, _, all⟩ :=
        prepared_puts_share_fresh_stamp index before after ops wall prepared distinct puts
      obtain ⟨prior, _, last⟩ := all op member body act
      have changed : (after op.key).record ≠ (before op.key).record := by
        intro h
        rw [h] at last
        omega
      cases e : enabled op.key <;> simp [notice, changed]
    | check =>
      obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
      rw [writes_at_member index _ before ops op member distinct]
      simp [notice, edit, act]
    | delete =>
      obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
      rw [writes_at_member index _ before ops op member distinct]
      cases e : enabled op.key <;> cases h : (before op.key).record with
      | none => simp [notice, edit, act, h, visible]
      | some r => cases r <;> simp [notice, edit, act, h, visible, slotFor]
  · have outside : ∀ op ∈ ops, k ≠ op.key := fun op h eq => used ⟨op, h, eq.symm⟩
    obtain ⟨stamp, _, rfl⟩ := Option.map_eq_some_iff.mp prepared
    rw [lane_outside enabled before k ops outside, untouched_document index _ before ops k outside]
    simp

-- Two histories of equal length leave the same marker and no live value.
-- Even knowing exactly how many events expired cannot recover their kinds.
private def history (middle : Change Unit) : Option (Stored Unit) × List Notice :=
  let index := fun (_ : Unit) (_ : Unit) => ([] : List Unit)
  let steps : List (Int × Change Unit) :=
    [(0, .put ()), (1, middle), (2, .put ()), (3, .delete)]
  let result := steps.foldl (fun (slot, events) (time, action) =>
    let op := Operation.mk () .any action
    (edit index (some time) op slot, events ++ (notice slot.record action).toList))
    (slotFor index () none, [])
  (result.1.record, result.2)

omit [DecidableEq Key] in
theorem expired_history_is_unrecoverable (restore : Option (Stored Unit) → Nat → List Notice) :
    let a := history (.put ())
    let b := history .delete
    a.1 = b.1 ∧ a.2.length = b.2.length ∧
      ¬ (restore a.1 a.2.length = a.2 ∧ restore b.1 b.2.length = b.2) := by
  refine ⟨rfl, rfl, ?_⟩
  rintro ⟨left, right⟩
  have different : [Notice.put, .put, .put, .delete] ≠ [.put, .delete, .put, .delete] := by decide
  exact different (left.symm.trans right)

abbrev Shadow (Key Body : Type) := Key → Option (Document Body)

structure View (Key Body Row : Type) where
  shadow : Shadow Key Body
  cover : Key → Row → Option (Document Body)
  count : Row → Int

def replace (s : Shadow Key Body) (k : Key) (d : Option (Document Body)) : Shadow Key Body :=
  fun i => if i = k then d else s i

def entry (eligible : Definition Key Body Row) (k : Key) (row : Row)
    (doc : Option (Document Body)) : Option (Document Body) :=
  doc.filter fun d => eligible.includes k d.body row

def total (eligible : Definition Key Body Row) (s : Shadow Key Body) (row : Row) :
    List Key → Int
  | [] => 0
  | k :: tail => contribution eligible k row (s k) + total eligible s row tail

def materialize (eligible : Definition Key Body Row) (keys : List Key)
    (s : Shadow Key Body) : View Key Body Row where
  shadow := s
  cover := fun k row => entry eligible k row (s k)
  count := fun row => total eligible s row keys

-- Treat a document's entire projected write as one guarded Hitch Apply.
-- A cover Put also refreshes non-indexed fields when the tuple is unchanged.
-- An unchanged counter keeps the live value even if it was never read.
def edits (eligible : Definition Key Body Row) (v : View Key Body Row) (k : Key)
    (old fresh : Option (Document Body)) (observed : Row → Int) : View Key Body Row where
  shadow := replace v.shadow k fresh
  cover := fun i row =>
    if i = k then
      match entry eligible k row fresh with
      | some d => some d
      | none => if (entry eligible k row old).isSome then none else v.cover i row
    else v.cover i row
  count := fun row =>
    let prev := contribution eligible k row old
    let next := contribution eligible k row fresh
    if prev = next then v.count row else observed row - prev + next

def reconcile (eligible : Definition Key Body Row) (v : View Key Body Row)
    (k : Key) (fresh : Option (Document Body)) : View Key Body Row :=
  edits eligible v k (v.shadow k) fresh v.count

omit [DecidableEq Key] in
theorem total_bounds (eligible : Definition Key Body Row)
    (s : Shadow Key Body) (row : Row) (keys : List Key) :
    0 ≤ total eligible s row keys ∧ total eligible s row keys ≤ keys.length := by
  induction keys with
  | nil => simp [total]
  | cons k tail ih =>
    simp only [total, contribution, List.length_cons]
    split <;> omega

theorem outside_total (eligible : Definition Key Body Row) (s : Shadow Key Body)
    (row : Row) (keys : List Key) (k : Key) (fresh : Option (Document Body))
    (outside : k ∉ keys) :
    total eligible (replace s k fresh) row keys = total eligible s row keys := by
  induction keys with
  | nil => rfl
  | cons head tail ih =>
    simp only [List.mem_cons, not_or] at outside
    obtain ⟨ne, rest⟩ := outside
    rw [total, total, ih rest]
    simp [replace, Ne.symm ne]

theorem exact_delta (eligible : Definition Key Body Row) (s : Shadow Key Body)
    (row : Row) (keys : List Key) (k : Key) (fresh : Option (Document Body))
    (unique : keys.Nodup) (member : k ∈ keys) :
    total eligible (replace s k fresh) row keys =
      adjust (total eligible s row keys) (contribution eligible k row (s k))
        (contribution eligible k row fresh) := by
  induction keys with
  | nil => simp at member
  | cons head tail ih =>
    obtain ⟨outside, distinct⟩ := List.nodup_cons.mp unique
    rw [total, total]
    rcases List.mem_cons.mp member with rfl | rest
    · rw [outside_total eligible s row tail k fresh outside]
      simp only [replace, ↓reduceIte, adjust]
      split <;> omega
    · have ne : head ≠ k := by rintro rfl; contradiction
      rw [ih distinct rest]
      simp only [replace, ne, ↓reduceIte, adjust]
      split <;> omega

-- Refinement to a full rebuild is stronger than checking the touched
-- tuple. Every shadow, cover and count (including other owners') agrees.
theorem reconcile_exact (eligible : Definition Key Body Row) (s : Shadow Key Body)
    (keys : List Key) (k : Key) (fresh : Option (Document Body))
    (unique : keys.Nodup) (member : k ∈ keys) :
    reconcile eligible (materialize eligible keys s) k fresh =
      materialize eligible keys (replace s k fresh) := by
  unfold reconcile edits materialize
  congr 1
  · funext i row
    by_cases same : i = k
    · subst i
      simp only [replace, ↓reduceIte]
      cases entry eligible k row fresh <;> cases entry eligible k row (s k) <;> rfl
    · simp [same, replace]
  · funext row
    exact (exact_delta eligible s row keys k fresh unique member).symm

theorem reconcile_idempotent (eligible : Definition Key Body Row) (s : Shadow Key Body)
    (keys : List Key) (k : Key) (fresh : Option (Document Body))
    (unique : keys.Nodup) (member : k ∈ keys) :
    let once := reconcile eligible (materialize eligible keys s) k fresh
    reconcile eligible once k fresh = once := by
  dsimp only
  rw [reconcile_exact eligible s keys k fresh unique member,
      reconcile_exact eligible _ keys k fresh unique member]
  apply congrArg (materialize eligible keys)
  funext i
  by_cases h : i = k <;> simp [replace, h]

-- Guard-only reconciliation is equivalent to the full transaction when
-- the current primary and shadow have the same visible image.
theorem reconcile_unchanged (eligible : Definition Key Body Row) (s : Shadow Key Body)
    (keys : List Key) (k : Key) (unique : keys.Nodup) (member : k ∈ keys) :
    reconcile eligible (materialize eligible keys s) k (s k) = materialize eligible keys s := by
  rw [reconcile_exact eligible s keys k (s k) unique member]
  apply congrArg (materialize eligible keys)
  funext i
  by_cases h : i = k <;> simp [replace, h]

-- On a coherent snapshot and a representable key population the computed
-- replacement cannot overflow or underflow. Validate before interpreting an
-- arithmetic error from mixed reads as an actual inconsistency.
theorem replacement_representable (eligible : Definition Key Body Row)
    (s : Shadow Key Body) (row : Row) (keys : List Key) (k : Key) (fresh : Option (Document Body))
    (unique : keys.Nodup) (member : k ∈ keys) (fits : keys.length < 2 ^ 64) :
    let n := adjust (total eligible s row keys) (contribution eligible k row (s k))
        (contribution eligible k row fresh)
    0 ≤ n ∧ n < 2 ^ 64 := by
  dsimp only
  rw [← exact_delta eligible s row keys k fresh unique member]
  have bound := total_bounds eligible (replace s k fresh) row keys
  omega

-- A mixed-cut plan records the physical primary, old shadow and touched
-- counters. A missing key is guarded by absence. Soundness is per key and
-- incarnation, as in the synchronous Apply proof. Counters may be shared
-- even when the two source documents and all covering keys are disjoint.
structure ReadSet (Body Row Rev : Type) where
  primary : Versioned Rev (Stored Body)
  shadow : Versioned Rev (Document Body)
  counter : Row → Versioned Rev Int

def ReadSet.current (r : ReadSet Body Row Rev) : Option (Document Body) :=
  visible (r.primary.map Prod.snd)

def ReadSet.old (r : ReadSet Body Row Rev) : Option (Document Body) :=
  r.shadow.map Prod.snd

def ReadSet.count (r : ReadSet Body Row Rev) (row : Row) : Int :=
  ((r.counter row).map Prod.snd).getD 0

def validated [DecidableEq Rev] (a b : Versioned Rev Value) : Prop :=
  RevisionSound a b ∧ sameRevision a b = true

-- Conditional on a successful atomic decision. No agreement on unrelated
-- counters is assumed. In particular, an unchanged tuple does not require
-- reading or writing its counter.
theorem guarded_reconcile [DecidableEq Rev] (eligible : Definition Key Body Row)
    (v : View Key Body Row) (k : Key) (observed live : ReadSet Body Row Rev)
    (old : live.old = v.shadow k) (counts : live.count = v.count)
    (primary : validated observed.primary live.primary)
    (shadow : validated observed.shadow live.shadow)
    (counters : ∀ row,
      contribution eligible k row observed.old ≠ contribution eligible k row observed.current →
      validated (observed.counter row) (live.counter row)) :
    edits eligible v k observed.old observed.current observed.count =
      reconcile eligible v k live.current := by
  have updated : observed.current = live.current :=
    congrArg visible (matched_observation _ _ primary.1 primary.2)
  have previous : observed.old = v.shadow k :=
    (matched_observation _ _ shadow.1 shadow.2).trans old
  have same : ∀ row,
      contribution eligible k row observed.old ≠ contribution eligible k row observed.current →
      observed.count row = v.count row := by
    intro row changed
    obtain ⟨sound, matched⟩ := counters row changed
    rw [← counts]
    simp only [ReadSet.count, matched_observation _ _ sound matched]
  rw [updated, previous] at same ⊢
  unfold reconcile edits
  congr 1
  funext row
  simp only
  split
  · rfl
  · rename_i changed
    rw [same row changed]

-- After quiescence every successful retry re-reads the final primary.
-- Failed attempts do not enter the sequence. Any finite order, including
-- repeated deliveries and interleaved repair pages, is permitted.
def catchUp (eligible : Definition Key Body Row) (final : Shadow Key Body)
    (v : View Key Body Row) : List Key → View Key Body Row
  | [] => v
  | k :: tail => catchUp eligible final (reconcile eligible v k (final k)) tail

theorem converges (eligible : Definition Key Body Row) (keys : List Key)
    (s final : Shadow Key Body) (done : List Key) (unique : keys.Nodup)
    (within : ∀ k ∈ done, k ∈ keys)
    (covered : ∀ k, k ∉ done → s k = final k) :
    catchUp eligible final (materialize eligible keys s) done =
      materialize eligible keys final := by
  induction done generalizing s with
  | nil => rw [catchUp, show s = final by funext k; exact covered k (by simp)]
  | cons k tail ih =>
    rw [catchUp, reconcile_exact eligible s keys k (final k) unique (within k List.mem_cons_self)]
    apply ih _ (fun i hi => within i (List.mem_cons_of_mem _ hi))
    intro i absent
    by_cases same : i = k
    · simp [replace, same]
    · simp [replace, same, covered i (by simp [same, absent])]

-- Every previously written source survives as a live row or a marker.
-- A completed sweep may use any finite pages and a fresh point read for
-- each key. It never needs a snapshot or the missing payload history.
theorem sweep_repairs_gap (eligible : Definition Key Body Row) (keys : List Key)
    (s : Shadow Key Body) (source : Key → Option (Stored Body)) (pages : List (List Key))
    (unique : keys.Nodup) (within : ∀ k ∈ pages.flatten, k ∈ keys)
    (neverWritten : ∀ k, source k = none → s k = none)
    (scanned : ∀ k, (source k).isSome → ∃ page ∈ pages, k ∈ page) :
    catchUp eligible (fun k => visible (source k)) (materialize eligible keys s) pages.flatten =
      materialize eligible keys (fun k => visible (source k)) := by
  apply converges eligible keys _ _ _ unique within
  intro k outside
  cases h : source k with
  | none => exact neverWritten k h
  | some record => exact False.elim (outside (List.mem_flatten.mpr (scanned k (by simp [h]))))

-- Synchronous covers already equal the committed source. A projection
-- can expose its previous membership until its own transaction succeeds.
theorem synchronous_and_eventual_differ (index : Key → Body → List Row)
    (eligible : Definition Key Body Row) (before after : Image Key Body Row)
    (ops : List (Operation Key Body)) (wall : Int)
    (consistent : IndexConsistent index before) (prepared : prepare index before ops wall = some after)
    (keys : List Key) (k : Key) (row : Row) (doc : Document Body)
    (wasMissing : visible (before k).record = none)
    (nowLive : (after k).record = some (.live doc)) (included : eligible.includes k doc.body row) :
    IndexConsistent index after ∧
    (materialize eligible keys (fun i => visible (before i).record)).cover k row = none ∧
    (materialize eligible keys (fun i => visible (after i).record)).cover k row = some doc := by
  refine ⟨prepare_preserves_index index before after ops wall consistent prepared, ?_⟩
  simp only [materialize, entry, wasMissing, nowLive]
  simp [visible, included]

/-!
A delivery is a prefix of one partition at its durable Group position.
Hitch verifies assignment, token and retention. Consumer progress requires
confirmed durable handling of every event in the offered prefix. Unknown
outcomes do not advance it, even in a world where the effect committed.
-/

def durable : Outcome → Bool
  | .committed => true
  | _ => false

def acknowledge (n : Nat) (results : List Outcome) : Bool :=
  decide (0 < n ∧ results.length = n) && results.all durable

omit [DecidableEq Key] in
theorem whole_delivery_only (n : Nat) (results : List Outcome) :
    acknowledge n results = true ↔ 0 < n ∧ results.length = n ∧
      ∀ result ∈ results, result = .committed := by
  have confirmed : ∀ x, durable x = true ↔ x = .committed := by
    intro x
    cases x <;> simp [durable]
  simp [acknowledge, List.all_eq_true, confirmed, and_assoc]

omit [DecidableEq Key] in
theorem unknown_blocks_ack (n : Nat) (results : List Outcome) (didCommit : Bool)
    (unknown : Outcome.unknown didCommit ∈ results) : acknowledge n results = false := by
  cases h : acknowledge n results with
  | false => rfl
  | true => cases (whole_delivery_only n results).mp h |>.2.2 _ unknown

-- The offered slice is bounded by Hitch's count and byte credits. A failed
-- or lost ACK can present the same slice again. Filtering by key witnesses
-- the lane order without imposing any order across partitions.
def resume (offered pending : List (Key × Notice)) (results : List Outcome)
    (ackRecorded : Bool) : List (Key × Notice) :=
  if acknowledge offered.length results && ackRecorded then pending else offered ++ pending

theorem lane_prefix_or_redelivery (offered pending : List (Key × Notice)) (results : List Outcome)
    (ackRecorded : Bool) (k : Key) :
    let forKey := fun xs : List (Key × Notice) => xs.filter (fun p => decide (p.1 = k))
    let left := resume offered pending results ackRecorded
    forKey left = forKey (offered ++ pending) ∨
      ((∀ result ∈ results, result = .committed) ∧
       forKey (offered ++ pending) = forKey offered ++ forKey left) := by
  unfold resume
  split
  · rename_i ack
    exact Or.inr ⟨((whole_delivery_only _ _).mp (Bool.and_eq_true_iff.mp ack).1).2.2,
      List.filter_append offered pending⟩
  · exact Or.inl rfl

-- A worker may reconcile a repeated key once per offered prefix. Expand
-- the outcome of that one fresh read and guarded decision to each occurrence.
-- The public consumer still has to process each individual notification.
omit [DecidableEq Key] in
theorem deduplicated_worker_ack (keys : List Key) (result : Key → Outcome) :
    acknowledge keys.length (keys.map result) = true ↔
      0 < keys.length ∧ ∀ k ∈ keys, result k = .committed := by
  simp [whole_delivery_only]

-- Retention and fair polling are assumptions on Hitch and the consumer.
-- While the prefix remains retained, advancing past any event witnesses a
-- delivery in which that event and every other offered effect were durable.
omit [DecidableEq Key] in
theorem retained_cannot_skip (offered pending : List (Key × Notice))
    (results : List Outcome) (ackRecorded : Bool) (event : Key × Notice)
    (retained : event ∈ offered ++ pending)
    (advanced : event ∉ resume offered pending results ackRecorded) :
    event ∈ offered ∧ ackRecorded ∧ results.length = offered.length ∧
    ∀ result ∈ results, result = .committed := by
  unfold resume at advanced
  split at advanced
  · rename_i ack
    obtain ⟨accepted, recorded⟩ := Bool.and_eq_true_iff.mp ack
    exact ⟨(List.mem_append.mp retained).resolve_right advanced, recorded,
      ((whole_delivery_only _ _).mp accepted).2⟩
  · exact False.elim (advanced retained)

end Flashlight.Projection
