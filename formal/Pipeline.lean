import Projection

namespace Flashlight.Projection.Pipeline

/-!
# Batch reconciliation

For a given counted tuple, addition and removal are computed separately.
The touched keys must be distinct. A repeated publication never adds another
contribution. The source and shadow may have been read at different times.
-/

-- Two documents swapping membership can net to zero even on a bad read.
theorem checking_only_net_misses_underflow :
    let observed : Int := 0
    let removed : Int := 1
    let added : Int := 1
    observed - removed + added = observed ∧ observed < removed := by decide

theorem duplicate_key_inflates_delta :
    let adds := fun (keys : List Nat) => keys.length
    adds [7, 7] ≠ adds [7] := by decide

section Batch

variable (d : Definition Key Body Row)

def removed (old fresh : Shadow Key Body) (r : Row) : List Key → Int
  | [] => 0
  | k :: ks =>
    let before := contribution d k r (old k)
    let after := contribution d k r (fresh k)
    (if before = after then 0 else before) + removed old fresh r ks

theorem delta (old fresh : Shadow Key Body) (r : Row) (batch : List Key) :
    removed d fresh old r batch - removed d old fresh r batch =
    total d fresh r batch - total d old r batch := by
  induction batch with
  | nil => rfl
  | cons k ks ih =>
    simp only [removed, total]
    split <;> split <;> omega

theorem removals_bound (old fresh : Shadow Key Body) (r : Row) (batch : List Key) :
    0 ≤ removed d old fresh r batch ∧ removed d old fresh r batch ≤ total d old r batch := by
  induction batch with
  | nil => simp [removed, total]
  | cons k ks ih =>
    have pos : 0 ≤ contribution d k r (old k) := by
      unfold contribution
      split <;> decide
    simp only [removed, total]
    split <;> omega

variable [DecidableEq Key]

def overlay (s fresh : Shadow Key Body) (batch : List Key) : Shadow Key Body :=
  fun k => if k ∈ batch then fresh k else s k

-- A guarded batch equals serial replacement at its validation cut.
theorem aggregate (s fresh : Shadow Key Body) (r : Row) (keys batch : List Key)
    (unique : keys.Nodup) (distinct : batch.Nodup) (subset : batch ⊆ keys) :
    total d (overlay s fresh batch) r keys =
      total d s r keys - total d s r batch + total d fresh r batch := by
  induction batch with
  | nil =>
    have eq : overlay s fresh [] = s := by funext i; simp [overlay]
    simp [eq, total]
  | cons k ks ih =>
    obtain ⟨outside, nodup⟩ := List.nodup_cons.mp distinct
    have expand : overlay s fresh (k :: ks) = replace (overlay s fresh ks) k (fresh k) := by
      funext i
      by_cases eq : i = k <;> simp [overlay, replace, eq]
    have untouched : overlay s fresh ks k = s k := by simp [overlay, outside]
    rw [expand, exact_delta d _ _ _ _ _ unique (subset List.mem_cons_self),
      ih nodup (fun _ h => subset (List.mem_cons_of_mem _ h)), untouched]
    simp only [adjust, total]
    split <;> omega

-- Removing all touched keys gives a lower bound on the old count. Guard a
-- suspected underflow or overflow before interpreting it as data corruption.
theorem arithmetic_safe (s fresh : Shadow Key Body) (r : Row) (keys batch : List Key)
    (unique : keys.Nodup) (distinct : batch.Nodup) (subset : batch ⊆ keys)
    (fits : keys.length < 2 ^ 64) :
    let n := total d s r keys
    let out := removed d s fresh r batch
    let added := removed d fresh s r batch
    0 ≤ out ∧ out ≤ n ∧ 0 ≤ n - out + added ∧ n - out + added < 2 ^ 64 := by
  let empty : Shadow Key Body := fun _ => none
  have zero : total d empty r batch = 0 := by
    clear distinct subset
    induction batch with
    | nil => rfl
    | cons k ks ih => simp [total, contribution, empty] at ih ⊢; exact ih
  have lower := (total_bounds d (overlay s empty batch) r keys).1
  rw [aggregate d s empty r keys batch unique distinct subset, zero] at lower
  have bounds := total_bounds d (overlay s fresh batch) r keys
  rw [aggregate d s fresh r keys batch unique distinct subset] at bounds
  have := removals_bound d s fresh r batch
  have := delta d s fresh r batch
  dsimp only
  omega

-- Each row of a counted index is read once when its tuple moves.
-- If the net change is zero no counter mutation is issued.
def applyBatch (v : View Key Body Row) (batch : List Key)
    (old fresh : Shadow Key Body) (observed : Row → Int) : View Key Body Row where
  shadow := overlay v.shadow fresh batch
  cover := fun k r => if k ∈ batch then entry d k r (fresh k) else v.cover k r
  count := fun r =>
    let out := removed d old fresh r batch
    let added := removed d fresh old r batch
    if out = added then v.count r else observed r - out + added

omit [DecidableEq Key] in
theorem same_total (a b : Shadow Key Body) (batch : List Key) (r : Row)
    (agree : ∀ k ∈ batch, a k = b k) :
    total d a r batch = total d b r batch := by
  induction batch with
  | nil => rfl
  | cons k ks ih =>
    rw [total, total, agree k List.mem_cons_self,
      ih (fun i hi => agree i (List.mem_cons_of_mem _ hi))]

theorem guarded_batch [DecidableEq Rev] (s live : Shadow Key Body)
    (keys batch : List Key) (observed : Key → ReadSet Body Row Rev)
    (atCommit : Key → ReadSet Body Row Rev)
    (counter current : Row → Versioned Rev Int)
    (unique : keys.Nodup) (distinct : batch.Nodup) (subset : batch ⊆ keys)
    (images : ∀ k ∈ batch, (atCommit k).old = s k ∧ (atCommit k).current = live k)
    (primary : ∀ k ∈ batch, validated (observed k).primary (atCommit k).primary)
    (shadow : ∀ k ∈ batch, validated (observed k).shadow (atCommit k).shadow)
    (counts : ∀ r, ((current r).map Prod.snd).getD 0 = total d s r keys)
    (guards : ∀ r,
      removed d (fun k => (observed k).old) (fun k => (observed k).current) r batch ≠ 0 ∨
      removed d (fun k => (observed k).current) (fun k => (observed k).old) r batch ≠ 0 →
      validated (counter r) (current r)) :
    applyBatch d (materialize d keys s) batch (fun k => (observed k).old)
      (fun k => (observed k).current) (fun r => ((counter r).map Prod.snd).getD 0) =
    materialize d keys (overlay s live batch) := by
  have fresh : ∀ k ∈ batch, (observed k).current = live k := by
    intro k hk
    obtain ⟨sound, matched⟩ := primary k hk
    exact (congrArg visible (matched_observation _ _ sound matched)).trans (images k hk).2
  have old : ∀ k ∈ batch, (observed k).old = s k := by
    intro k hk
    obtain ⟨sound, matched⟩ := shadow k hk
    exact (matched_observation _ _ sound matched).trans (images k hk).1
  unfold applyBatch materialize
  congr 1
  · funext k
    by_cases h : k ∈ batch <;> simp [overlay, h, fresh]
  · funext k r
    by_cases h : k ∈ batch <;> simp [overlay, h, fresh]
  · funext r
    have change := delta d (fun k => (observed k).old) (fun k => (observed k).current) r batch
    rw [same_total d _ live batch r fresh, same_total d _ s batch r old] at change
    rw [aggregate d s live r keys batch unique distinct subset]
    dsimp only
    split
    · omega
    · obtain ⟨sound, matched⟩ := guards r (by omega)
      rw [matched_observation _ _ sound matched, counts]
      omega

-- Reprocessing an ACK-lost batch at the same final primary image is harmless,
-- even if a different partitioning or order of distinct keys is chosen.
theorem replay (s live : Shadow Key Body) (first again : List Key)
    (same : ∀ k, k ∈ first ↔ k ∈ again) :
    overlay (overlay s live first) live again = overlay s live first := by
  funext k
  by_cases h : k ∈ first
  · simp [overlay, h, (same k).mp h]
  · simp [overlay, h, mt (same k).mpr h]

theorem disjoint_commute (s a b : Shadow Key Body) (left right : List Key)
    (disjoint : ∀ k ∈ left, k ∉ right) :
    overlay (overlay s a left) b right = overlay (overlay s b right) a left := by
  funext k
  by_cases h : k ∈ left
  · simp [overlay, h, disjoint k h]
  · simp [overlay, h]

-- At quiescence, serialize the successful decisions of all workers. Lost
-- ACKs, partial waves and takeover can change the order and grouping.
def applied (s final : Shadow Key Body) (batches : List (List Key)) : Shadow Key Body :=
  batches.foldl (fun prior batch => overlay prior final batch) s

theorem converged (s final : Shadow Key Body) (batches : List (List Key))
    (seen : ∀ k, k ∉ batches.flatten → s k = final k) :
    applied s final batches = final := by
  unfold applied
  induction batches generalizing s with
  | nil =>
    funext k
    exact seen k (by simp)
  | cons batch rest ih =>
    rw [List.foldl_cons]
    apply ih
    intro k outside
    by_cases member : k ∈ batch
    · simp [overlay, member]
    · simp [overlay, member, seen k (by simp [member, outside])]

end Batch

/-!
# Prefix processing

One unfiltered protected projection partition in one cluster. The start
offset of each range follows from the preceding lengths. The first event
in a frame carries that offset even when the durable cursor is behind.
The protocol accepts whole contiguous prefixes only. Hitch's additional
ability to mark ranges complete behind a gap is unused.
-/

theorem cursor_is_not_frame_start :
    let cursor := 10
    let preceding := 3
    let secondStart := cursor + preceding
    cursor < secondStart ∧ cursor + 1 ≠ secondStart + 1 := by decide

theorem acking_a_later_range_as_a_prefix_skips :
    let finished := [true, false, true]
    finished.getLast? = some true ∧ finished.all id = false := by decide

structure Fence where
  incarnation : Nat
  generation : Nat
  epoch : Nat
  owner : Nat
  deriving DecidableEq

structure Slice (Key : Type) where
  keys : List Key
  bytes : Nat

abbrev Ranges (Key : Type) := List (Slice Key)

def streamKeys (rs : Ranges Key) : List Key := rs.flatMap Slice.keys

def bytes (rs : Ranges Key) : Nat := (rs.map Slice.bytes).sum

def fits (rs : Ranges Key) : Prop :=
  rs.length ≤ 4 ∧ (streamKeys rs).length ≤ 64 ∧ bytes rs ≤ 256 * 1024

theorem suffix_fits (front rest : Ranges Key) (bound : fits (front ++ rest)) :
    fits rest := by
  simp only [fits, streamKeys, bytes, List.length_append, List.flatMap_append,
    List.map_append, List.sum_append] at *
  omega

-- A ticket abstracts Hitch's authenticated, distinct token vector in order.
-- Before issuing it the worker must have processed every key of every range.
structure Ticket (Key : Type) where
  fence : Fence
  first : Nat
  ranges : Ranges Key

def Ticket.stop (t : Ticket Key) := t.first + (streamKeys t.ranges).length

def finished (ticket : Ticket Key) (result : Key → Outcome) :=
  let ks := streamKeys ticket.ranges
  acknowledge ks.length (ks.map result) = true

-- Every enrolled occurrence with the same key gets the same result of its
-- one guarded reconciliation. A collection without an asynchronous index
-- has no projection obligation. All chunks of the wave must succeed.
theorem joined_chunks (t : Ticket Key) (projects : Key → Bool)
    (chunks : List (List Key)) (result : Key → Outcome)
    (nonempty : streamKeys t.ranges ≠ [])
    (coverage : ∀ k, k ∈ chunks.flatten ↔ k ∈ streamKeys t.ranges ∧ projects k) :
    finished t (fun k => if projects k then result k else .committed) ↔
      ∀ batch ∈ chunks, ∀ k ∈ batch, result k = .committed := by
  unfold finished
  rw [deduplicated_worker_ack]
  constructor
  · rintro ⟨_, done⟩ batch member k hk
    obtain ⟨offered, selected⟩ := (coverage k).mp (List.mem_flatten.mpr ⟨batch, member, hk⟩)
    simpa [selected] using done k offered
  · intro done
    refine ⟨List.length_pos_iff.mpr nonempty, ?_⟩
    intro k hk
    by_cases selected : projects k
    · obtain ⟨batch, member, inBatch⟩ := List.mem_flatten.mp ((coverage k).mpr ⟨hk, selected⟩)
      simp [selected, done batch member k inBatch]
    · simp [selected]

-- The ledger and result map are proof witnesses. Only the issued ranges
-- and committed cursor need to survive takeover. Lost replies may have
-- already promoted a ready wave or may leave it pending.
structure Window (Key : Type) where
  fence : Fence
  next : Nat
  pending : Ranges Key
  ledger : Nat
  ready : Option (Ticket Key × (Key → Outcome))

def initial (f : Fence) (start : Nat) : Window Key :=
  ⟨f, start, [], start, none⟩

def currentTicket (s : Window Key) (t : Ticket Key) :=
  t.fence = s.fence ∧ t.first = s.next ∧ ∃ tail, s.pending = t.ranges ++ tail

def safe (s : Window Key) : Prop :=
  fits s.pending ∧ s.next ≤ s.ledger ∧
    ∀ t result, s.ready = some (t, result) →
      currentTicket s t ∧ finished t result ∧ t.stop ≤ s.ledger

def revoke (s : Window Key) (newFence : Fence) : Window Key :=
  { s with fence := newFence, pending := [], ready := none }

inductive Reload
  | split | merge | leader | reconnect | duplicate | failure

inductive Step : Window Key → Window Key → Prop where
  | issue (s : Window Key) (frame : Slice Key) (first : Nat)
      (contiguous : first = s.next + (streamKeys s.pending).length)
      (positive : frame.keys ≠ []) (bound : fits (s.pending ++ [frame])) :
      Step s { s with pending := s.pending ++ [frame] }
  | complete (s : Window Key) (t : Ticket Key) (result : Key → Outcome)
      (matchesWindow : currentTicket s t) (confirmed : finished t result) :
      Step s { s with ready := some (t, result), ledger := max s.ledger t.stop }
  | ack (s : Window Key) (t : Ticket Key) (tail : Ranges Key)
      (result : Key → Outcome)
      (vector : s.ready = some (t, result)) (prefixMatch : s.pending = t.ranges ++ tail)
      (authority : t.fence = s.fence) :
      Step s { s with next := t.stop, pending := tail, ready := none }
  | discard (s : Window Key) : Step s { s with ready := none }
  | takeover (s : Window Key) (newFence : Fence) (changed : newFence ≠ s.fence) :
      Step s (revoke s newFence)
  | reload (s : Window Key) (reason : Reload) : Step s s

theorem initial_safe (f : Fence) (start : Nat) : safe (initial f start : Window Key) := by
  simp [safe, initial, fits, streamKeys, bytes]

theorem preserve {s u : Window Key} (inv : safe s) (step : Step s u) :
    safe u ∧ s.next ≤ u.next ∧ s.ledger ≤ u.ledger := by
  obtain ⟨bound, covered, valid⟩ := inv
  cases step with
  | issue frame first contiguous positive credit =>
    refine ⟨⟨credit, covered, ?_⟩, Nat.le_refl _, Nat.le_refl _⟩
    intro t result ready
    obtain ⟨⟨lease, start, tail, prefixMatch⟩, done, recorded⟩ := valid t result ready
    refine ⟨⟨lease, start, tail ++ [frame], ?_⟩, done, recorded⟩
    simp [prefixMatch]
  | complete t result matchesWindow confirmed =>
    refine ⟨⟨bound, Nat.le_trans covered (Nat.le_max_left ..), ?_⟩, Nat.le_refl _,
      Nat.le_max_left ..⟩
    intro other observed ready
    simp only [Option.some.injEq, Prod.mk.injEq] at ready
    obtain ⟨rfl, rfl⟩ := ready
    exact ⟨matchesWindow, confirmed, Nat.le_max_right ..⟩
  | ack t tail result vector prefixMatch authority =>
    obtain ⟨⟨_, start, _⟩, _, recorded⟩ := valid t result vector
    rw [prefixMatch] at bound
    refine ⟨⟨suffix_fits _ tail bound, recorded, by simp⟩, ?_, Nat.le_refl _⟩
    simp [Ticket.stop, start]
  | discard => exact ⟨⟨bound, covered, by simp⟩, Nat.le_refl _, Nat.le_refl _⟩
  | takeover => simp [revoke, safe, covered, fits, streamKeys, bytes]
  | reload => exact ⟨⟨bound, covered, valid⟩, Nat.le_refl _, Nat.le_refl _⟩

inductive Trace (s : Window Key) : Window Key → Prop where
  | refl : Trace s s
  | tail {u v : Window Key} (earlier : Trace s u) (step : Step u v) : Trace s v

theorem safe_trace {s u : Window Key} (inv : safe s) (trace : Trace s u) :
    safe u ∧ s.next ≤ u.next ∧ s.ledger ≤ u.ledger := by
  induction trace with
  | refl => exact ⟨inv, Nat.le_refl _, Nat.le_refl _⟩
  | tail _ step ih =>
    obtain ⟨done, next, progress⟩ := preserve ih.1 step
    exact ⟨done, Nat.le_trans ih.2.1 next, Nat.le_trans ih.2.2 progress⟩

theorem only_durable_prefix {s u : Window Key} (inv : safe s)
    (step : Step s u) (advanced : s.next < u.next) :
    ∃ t result, s.ready = some (t, result) ∧ currentTicket s t ∧
      u.next = t.stop ∧ s.pending = t.ranges ++ u.pending ∧
      ∀ k ∈ streamKeys t.ranges, result k = .committed := by
  cases step with
  | ack t tail result vector prefixMatch authority =>
    obtain ⟨active, done, _⟩ := inv.2.2 t result vector
    exact ⟨t, result, vector, active, rfl, prefixMatch,
      ((deduplicated_worker_ack _ _).mp done).2⟩
  | _ => simp [revoke] at advanced

theorem ambiguous_blocks_completion (t : Ticket Key) (result : Key → Outcome)
    (k : Key) (mem : k ∈ streamKeys t.ranges) (committed : Bool)
    (unknown : result k = .unknown committed) : ¬ finished t result := by
  intro done
  have confirmed := ((deduplicated_worker_ack _ _).mp done).2 k mem
  rw [unknown] at confirmed
  contradiction

theorem can_finish (s : Window Key) (t : Ticket Key) (result : Key → Outcome)
    (admitted : currentTicket s t) (confirmed : finished t result) :
    ∃ u, Trace s u ∧ u.next = t.stop ∧ s.pending = t.ranges ++ u.pending := by
  obtain ⟨tail, prefixMatch⟩ := admitted.2.2
  exact ⟨_, .tail (.tail .refl (.complete s t result admitted confirmed))
    (.ack _ t tail result rfl prefixMatch admitted.1), rfl, prefixMatch⟩

theorem old_token_fenced (s : Window Key) (t : Ticket Key) (active : currentTicket s t)
    (f : Fence) (changed : f ≠ s.fence) :
    (revoke s f).next = s.next ∧ ¬ currentTicket (revoke s f) t :=
  ⟨rfl, fun late => changed (late.1.symm.trans active.1)⟩

theorem delayed_duplicate (s u : Window Key) (t : Ticket Key)
    (active : currentTicket s t) (advanced : s.next < u.next) :
    ¬ currentTicket u t := by
  intro replayed
  exact (Nat.ne_of_lt advanced) (active.2.1.symm.trans replayed.2.1)

-- Fifteen full images leave room for the chosen framing allowance.
-- A budget rejection on any larger batch strictly decreases both halves.
theorem page_bound :
    15 * (262528 + 1024) ≤ 4 * 1024 * 1024 ∧
    4 * 1024 * 1024 < 16 * (262528 + 1024) := by omega

theorem subdivision_terminates (n : Nat) (multiple : 1 < n) :
    0 < n / 2 ∧ n / 2 < n ∧ 0 < n - n / 2 ∧ n - n / 2 < n := by omega

-- A valid wave is a prefix of the outstanding ranges. Each distinct key
-- can occur in one chunk only. Joining all slots precedes the ACK.
theorem wave_bound (s : Window Key) (t : Ticket Key) (inv : safe s)
    (ticket : currentTicket s t) (distinctCount : Nat)
    (dedup : distinctCount ≤ (streamKeys t.ranges).length) :
    fits t.ranges ∧ (distinctCount + 15) / 16 ≤ 4 := by
  have credit := inv.1
  obtain ⟨tail, h⟩ := ticket.2.2
  rw [h] at credit
  simp only [fits, streamKeys, bytes, List.length_append, List.flatMap_append,
    List.map_append, List.sum_append] at *
  omega

/-!
# Managed assignment

The projection roster is per partition. Owner includes both principal and
consumer. The parked slot has its own identifier. An unchanged assignment
keeps its tokens. The next wave after a changed assignment starts at the
durable cursor. Lease expiry can independently rotate the epoch.
-/

structure Control (Key : Type) where
  window : Window Key
  revision : Nat
  roster : Nat

def ceiling : List Nat → Nat
  | [] => 0
  | r :: rs => max r (ceiling rs)

theorem new_roster (observations : List Nat) (old : Nat) (read : old ∈ observations) :
    old < ceiling observations + 1 := by
  induction observations with
  | nil => simp at read
  | cons r rs ih =>
    rw [ceiling]
    rcases List.mem_cons.mp read with eq | tail
    · omega
    · have := ih tail
      omega

def rotate (s : Window Key) (winner : Nat) : Window Key :=
  if s.fence.owner = winner then s
  else revoke s { s.fence with owner := winner, generation := s.fence.generation + 1 }

def assign (c : Control Key) (incarnation expected roster winner : Nat) : Control Key :=
  if incarnation = c.window.fence.incarnation ∧ expected = c.revision ∧ c.roster < roster
  then ⟨rotate c.window winner, c.revision + 1, roster⟩
  else c

-- Every partition, whether already updated or still awaiting a decision,
-- admits a trace preserving its invariant. A partial plan needs no rollback.
theorem assignment_trace (c : Control Key) (incarnation expected roster winner : Nat) :
    Trace c.window (assign c incarnation expected roster winner).window ∧
    (assign c incarnation expected roster winner).window.next = c.window.next := by
  unfold assign
  split
  · dsimp only
    unfold rotate
    split
    · exact ⟨.refl, rfl⟩
    · exact ⟨.tail .refl (.takeover _ _ (by
        intro e
        have x := congrArg Fence.generation e
        simp at x)), rfl⟩
  · exact ⟨.refl, rfl⟩

theorem stale_inspect (c : Control Key) (incarnation expected roster winner : Nat)
    (stale : incarnation ≠ c.window.fence.incarnation ∨ expected ≠ c.revision ∨ roster ≤ c.roster) :
    assign c incarnation expected roster winner = c := by
  unfold assign
  split
  · omega
  · rfl

theorem winning_twice (s : Window Key) : rotate s s.fence.owner = s := by simp [rotate]

theorem return_after_takeover (s : Window Key) (t : Ticket Key) (live : currentTicket s t)
    (other : Nat) (different : s.fence.owner ≠ other) :
    ¬ currentTicket (rotate (rotate s other) s.fence.owner) t := by
  intro accepted
  have same := congrArg Fence.generation (live.1.symm.trans accepted.1)
  simp [rotate, revoke, different, Ne.symm different] at same
  omega

/-!
# External readers

The projected feed itself rejects selectors, expiry and quarantine. External
readers use one range at a time. The collection name is encoded by byte
length followed by its bytes. Lifting bytes to Nat abstracts the length
check in the key codec.
-/

def primaryPrefix (collection : List Nat) := 1 :: collection.length :: collection

theorem prefix_exact (want actual id : List Nat) :
    (∃ suffix, primaryPrefix want ++ suffix = primaryPrefix actual ++ id) ↔ want = actual := by
  constructor
  · rintro ⟨suffix, eq⟩
    simp [primaryPrefix] at eq
    have taken := congrArg (List.take want.length) eq.2
    rw [List.take_left, eq.1, List.take_left] at taken
    exact taken
  · rintro rfl
    exact ⟨id, rfl⟩

def skip (matchesEvent : Event → Bool) (outstanding : Bool)
    (history : List Event) : List Event :=
  if outstanding then history else history.dropWhile fun e => !matchesEvent e

theorem no_filter_loss (matchesEvent : Event → Bool) (outstanding : Bool)
    (history : List Event) :
    (skip matchesEvent outstanding history).filter matchesEvent = history.filter matchesEvent := by
  cases outstanding with
  | true => rfl
  | false =>
    induction history with
    | nil => rfl
    | cons h tail ih =>
      cases selected : matchesEvent h <;> simp [skip, List.dropWhile, selected] at ih ⊢
      exact ih

-- A duplicate ACK can report a cursor beyond the end of its range.
-- After the ACK the stream may already have skipped the next nonmatch.
theorem retry_after_filter :
    let deliveredEnd := 4
    let suffix := [false, true]
    let rest := skip id false suffix
    let cursor := deliveredEnd + (suffix.length - rest.length)
    deliveredEnd < cursor ∧ rest = [true] := by decide

-- Inductively, the minimum of the protected and quarantined positions
-- cannot exceed any of them. A replay horizon may advance past the reader.
def trimLimit (tail : Nat) : List Nat → Nat
  | [] => tail
  | p :: ps => min p (trimLimit tail ps)

theorem protected_retained (tail : Nat) (pins : List Nat)
    (cursor discardBefore : Nat) (pinned : cursor ∈ pins)
    (trim : discardBefore ≤ trimLimit tail pins) : discardBefore ≤ cursor := by
  induction pins with
  | nil => simp at pinned
  | cons p ps ih =>
    rw [trimLimit] at trim
    rcases List.mem_cons.mp pinned with eq | mem
    · omega
    · exact ih mem (by omega)

theorem replay_can_expire :
    let next := 3
    let endOffset := 10
    let protectedCursor := 7
    next < trimLimit endOffset [protectedCursor] := by decide

end Flashlight.Projection.Pipeline
