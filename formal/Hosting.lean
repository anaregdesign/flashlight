import Authentication
import Configuration

/- A caller is classified after the certificate and URI checks and before
   decoding. A drain signals watches, which release their slots on return.
   Closing storage is a separate transition after the last release. -/
namespace Hosting

open ServerConfig Authentication

def configure (listener slots : Slot) : Result :=
  if resolve .forbidden listener = .skip then resolve .defaulted slots else .reject

theorem settings (l s : Slot) :
    configure l s ≠ .reject ↔ l = .missing ∧ (s = .missing ∨ s = .valid) := by
  cases l <;> cases s <;> decide

def check (trusted : Bool) (names : List (Option String)) (grant : List String) : Decision :=
  permit (identity (if trusted then .verified else .unverified) names "") grant

theorem access (t : Bool) (ns : List (Option String)) (g : List String) :
    check t ns g = .allowed ↔ t = true ∧ ∃ id, ns = [some id] ∧ id ∈ g := by
  unfold check
  rw [allowed_iff]
  simp only [exact]
  cases t <;> simp

structure State where
  unary : Nat := 0
  watch : Nat := 0
  draining : Bool := false
  closed : Bool := false
  completed : Nat := 0
  deriving DecidableEq, Repr

inductive Event where
  | unary | watch | finishUnary | finishWatch | drain | close
  deriving DecidableEq, Repr

inductive Reply where
  | ok | overloaded | unavailable | busy
  deriving DecidableEq, Repr

def step (limit : Nat) (s : State) (e : Event) : State × Reply :=
  match e with
  | .unary =>
    if s.draining then (s, .unavailable)
    else if s.unary < limit then ({s with unary := s.unary + 1}, .ok)
    else (s, .overloaded)
  | .watch =>
    if s.draining then (s, .unavailable)
    else if s.watch < limit then ({s with watch := s.watch + 1}, .ok)
    else (s, .overloaded)
  | .finishUnary =>
    if s.unary > 0 then ({s with unary := s.unary - 1, completed := s.completed + 1}, .ok)
    else (s, .busy)
  | .finishWatch =>
    if s.watch > 0 then ({s with watch := s.watch - 1, completed := s.completed + 1}, .ok)
    else (s, .busy)
  | .drain => ({s with draining := true}, .ok)
  | .close =>
    if s.draining && s.unary == 0 && s.watch == 0 then ({s with closed := true}, .ok)
    else (s, .busy)

def Safe (limit : Nat) (s : State) : Prop :=
  s.unary ≤ limit ∧ s.watch ≤ limit ∧
  (s.closed = true → s.draining = true ∧ s.unary = 0 ∧ s.watch = 0)

theorem preserved (limit : Nat) (s : State) (e : Event) (h : Safe limit s) :
    Safe limit (step limit s e).1 := by
  unfold Safe at *
  cases e <;> simp only [step] <;> (repeat' split) <;> simp_all <;> omega

def run (limit : Nat) (es : List Event) : State :=
  es.foldl (fun s e => (step limit s e).1) {}

theorem safe_trace (limit : Nat) (es : List Event) : Safe limit (run limit es) := by
  have aux (s : State) (h : Safe limit s) :
      Safe limit (es.foldl (fun t e => (step limit t e).1) s) := by
    induction es generalizing s with
    | nil => exact h
    | cons e _ ih => exact ih _ (preserved limit s e h)
  exact aux {} (by simp [Safe])

theorem unary_available (n : Nat) (s : State) :
    (step n s .unary).2 = .ok ↔ s.draining = false ∧ s.unary < n := by
  simp only [step]; (repeat' split) <;> simp_all

theorem watch_available (n : Nat) (s : State) :
    (step n s .watch).2 = .ok ↔ s.draining = false ∧ s.watch < n := by
  simp only [step]; (repeat' split) <;> simp_all

theorem rejected (n : Nat) (s : State) (e : Event) (h : (step n s e).2 ≠ .ok) :
    (step n s e).1 = s := by
  cases e <;> simp only [step] at h ⊢ <;> (repeat' split) <;> simp_all

theorem finish_watch (n : Nat) (s : State) (h : s.watch > 0) :
    (step n s .finishWatch).1.completed = s.completed + 1 ∧
    (step n s .finishWatch).1.watch + 1 = s.watch := by
  simp [step, h]; omega

theorem drain_blocks (n : Nat) (s : State) (h : s.draining = true) :
    step n s .unary = (s, .unavailable) ∧ step n s .watch = (s, .unavailable) := by
  simp [step, h]

theorem cleanup (n : Nat) (s : State) :
    (step n s .close).2 = .ok ↔ s.draining = true ∧ s.unary = 0 ∧ s.watch = 0 := by
  simp only [step]; (repeat' split) <;> simp_all [and_assoc]

theorem recovered : run 1 [.watch, .watch, .unary, .finishUnary, .drain, .finishWatch, .close, .close] =
    {draining := true, closed := true, completed := 2} := by decide
end Hosting

namespace Hosting.Worker
open ServerConfig

-- Only the presence and validity of the two assignment settings matter here.
def accepts (principal partition : Slot) : Bool :=
  (resolve .optional principal == .skip && resolve .required partition == .explicit) ||
  (resolve .required principal == .explicit && resolve .forbidden partition == .skip)

theorem exclusive (a b : Slot) : accepts a b = true ↔
    (a = .valid ∧ b = .missing) ∨ (a = .missing ∧ b = .valid) := by
  cases a <;> cases b <;> decide

-- A close observation is made after the join. A close racing a return is
-- compared separately in Go with a paused worker and a release observer.
inductive Stage where
  | fresh | running | returned | released
  deriving DecidableEq, Repr

inductive Action where
  | start | finish | close
  deriving DecidableEq, Repr

def advance : Stage → Action → Stage × Bool
  | .fresh, .start => (.running, true)
  | .running, .finish => (.returned, true)
  | _, .close => (.released, true)
  | s, _ => (s, false)

theorem start_iff (s : Stage) :
    (advance s .start).2 = true ↔ s = .fresh := by
  cases s <;> decide

theorem closed (s : Stage) (e : Action) :
    advance s .close = (.released, true) ∧ (advance .released e).1 = .released := by
  cases s <;> cases e <;> decide

def starts (s : Stage) : List Action → Nat
  | [] => 0
  | a :: es => (if a == .start && (advance s a).2 then 1 else 0) + starts (advance s a).1 es

theorem at_most_once (s : Stage) (es : List Action) :
    starts s es ≤ if s = .fresh then 1 else 0 := by
  induction es generalizing s with
  | nil => simp [starts]
  | cons e _ ih =>
    have h := ih (advance s e).1
    cases s <;> cases e <;> simp [starts, advance] at h ⊢ <;> omega

-- Document access is scoped by the selected Runtime. A Group only affects watches.
def permits (callers namespaces : List String) (caller db _group : String) : Bool :=
  callers.contains caller && namespaces.contains db

theorem access_iff (cs ds : List String) (c d g : String) :
    permits cs ds c d g = true ↔ c ∈ cs ∧ d ∈ ds := by simp [permits]

theorem group_independent (cs ds : List String) (c d g h : String) :
    permits cs ds c d g = permits cs ds c d h := rfl
end Hosting.Worker
