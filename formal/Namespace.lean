import Std

namespace Flashlight.Naming

/- FL-NS-01. A Keyspace is the literal ASCII encoding of two fields.
   Reject invalid inputs before formatting. No implicit fallback, normalization,
   shortening or case conversion is part of this contract. -/
structure Scope where
  product : List Char
  namespaceName : List Char
  deriving DecidableEq

def lower := "abcdefghijklmnopqrstuvwxyz".toList
def alphabet := lower ++ "0123456789-".toList
def products := ["flashlight".toList]

def slug : List Char → Bool
  | [] => false
  | c :: cs => lower.contains c && cs.all alphabet.contains

def component (s : List Char) : Prop :=
  ∃ c cs, s = c :: cs ∧ c ∈ lower ∧ ∀ d ∈ cs, d ∈ alphabet

theorem slug_exact (s : List Char) : slug s = true ↔ component s := by
  cases s <;> simp [slug, component, List.all_eq_true, and_assoc]

def raw (s : Scope) : List Char :=
  s.product ++ ('.' :: s.namespaceName)

def width (s : Scope) : Nat :=
  s.product.length + s.namespaceName.length + 1

def legal (s : Scope) : Prop :=
  component s.product ∧
  component s.namespaceName ∧ s.product ∈ products ∧ width s ≤ 64

def encode (s : Scope) : Option String :=
  if slug s.product && slug s.namespaceName &&
     products.contains s.product && decide ((raw s).length ≤ 64)
  then some (String.ofList (raw s))
  else none

theorem raw_length (s : Scope) : (raw s).length = width s := by
  simp [raw, width]
  omega

theorem encode_exact (s : Scope) (k : String) :
    encode s = some k ↔ legal s ∧ String.ofList (raw s) = k := by
  simp [encode, legal, raw_length, slug_exact, and_assoc]

theorem component_chars {s : List Char} (h : component s) (c : Char) (hc : c ∈ s) :
    c ∈ alphabet := by
  obtain ⟨a, t, rfl, ha, ht⟩ := h
  rcases List.mem_cons.mp hc with rfl | hmem
  · exact List.mem_append.mpr (Or.inl ha)
  · exact ht c hmem

theorem dot_free {s : List Char} (h : component s) : '.' ∉ s := by
  intro hd
  exact (by decide : '.' ∉ alphabet) (component_chars h '.' hd)

/-- Read up to one separator. Only the left inverse on legal inputs is used. -/
def cut : List Char → List Char × List Char
  | [] => ([], [])
  | c :: cs =>
    if c = '.' then ([], cs) else (c :: (cut cs).1, (cut cs).2)

theorem cut_append (x y : List Char) (h : '.' ∉ x) :
    cut (x ++ ('.' :: y)) = (x, y) := by
  induction x with
  | nil => simp [cut]
  | cons c cs ih =>
    simp only [List.mem_cons, not_or] at h
    simp [cut, Ne.symm h.1, ih h.2]

def unpack (k : String) : Scope :=
  let (prod, ns) := cut k.toList
  ⟨prod, ns⟩

theorem left_inverse {s : Scope} {k : String} (h : encode s = some k) : unpack k = s := by
  obtain ⟨⟨hp, _⟩, rfl⟩ := (encode_exact s k).mp h
  simp only [unpack, String.toList_ofList, raw, cut_append _ _ (dot_free hp)]

theorem no_collision {s t : Scope} {k : String}
    (hs : encode s = some k) (ht : encode t = some k) : s = t :=
  (left_inverse hs).symm.trans (left_inverse ht)

theorem component_bytes {s : List Char} (h : component s) :
    (String.ofList s).utf8ByteSize = s.length := by
  have ascii : alphabet.all (fun c => decide (c.utf8Size = 1)) = true := by decide
  have all : ∀ c ∈ s, c.utf8Size = 1 :=
    fun c hc => of_decide_eq_true (List.all_eq_true.mp ascii c (component_chars h c hc))
  clear h
  induction s with
  | nil => simp
  | cons c cs ih =>
    simp only [String.ofList_cons, String.utf8ByteSize_append, String.utf8ByteSize_singleton,
      all c (by simp), ih (fun d hd => all d (by simp [hd])), List.length_cons, Nat.add_comm]

theorem exact_bytes {s : Scope} {k : String} (h : encode s = some k) :
    k.utf8ByteSize = width s ∧ k.utf8ByteSize ≤ 64 := by
  obtain ⟨⟨hp, hn, _, limit⟩, rfl⟩ := (encode_exact s k).mp h
  have dot : '.'.utf8Size = 1 := by decide
  simp only [raw, String.ofList_append, String.ofList_cons, String.utf8ByteSize_append,
    String.utf8ByteSize_singleton, dot, component_bytes hp, component_bytes hn]
  unfold width at *
  omega

def resolve (input : String) := encode ⟨"flashlight".toList, input.toList⟩

theorem distinct {a b key : String} (ha : resolve a = some key)
    (hb : resolve b = some key) : a = b := by
  have eq := congrArg Scope.namespaceName (no_collision ha hb)
  simpa using congrArg String.ofList eq

theorem accepted64 : (resolve (String.ofList (List.replicate 53 'a'))).isSome := by decide
theorem rejected65 : resolve (String.ofList (List.replicate 54 'a')) = none := by decide

theorem exampleFlint : resolve "flint" = some "flashlight.flint" ∧
    resolve "flashlight.flint" = none ∧ resolve "" = none ∧ resolve "Flint" = none := by decide

-- FL-NS-03. History and authorization are verified independently of name routing.
def select (registered : List String) (input : String) : Option String :=
  if registered.contains input then resolve input else none

theorem selected_iff (r : List String) (n k : String) :
    select r n = some k ↔ n ∈ r ∧ resolve n = some k := by
  simp [select]

-- FL-NS-04. One invocation can return a retry, yield or fail. Only a
-- nonempty completed delivery on the current assignment is eligible for ACK.
def canAck (events : Nat) (owner finished uncertain : Bool) :=
  decide (0 < events) && owner && finished && !uncertain

theorem ack_iff (n : Nat) (o f u : Bool) : canAck n o f u = true ↔
    0 < n ∧ o = true ∧ f = true ∧ u = false := by
  simp [canAck, and_assoc]

end Flashlight.Naming
