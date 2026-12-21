import Hosting
open Hosting ServerConfig Authentication

-- Check the exported proof signatures independently of the model.
example (l s : Slot) : configure l s ≠ .reject ↔ l = .missing ∧
    (s = .missing ∨ s = .valid) := settings l s
example (t : Bool) (ns : List (Option String)) (g : List String) :
    check t ns g = .allowed ↔ t = true ∧ ∃ id, ns = [some id] ∧ id ∈ g := access t ns g
example (n : Nat) (es : List Event) : Safe n (run n es) := safe_trace n es
example (n : Nat) (s : State) (e : Event) (h : Safe n s) :
    Safe n (step n s e).1 := preserved n s e h
example (n : Nat) (s : State) :
    (step n s .unary).2 = .ok ↔ s.draining = false ∧ s.unary < n := unary_available n s
example (n : Nat) (s : State) :
    (step n s .watch).2 = .ok ↔ s.draining = false ∧ s.watch < n := watch_available n s
example (n : Nat) (s : State) (e : Event) (h : (step n s e).2 ≠ .ok) :
    (step n s e).1 = s := rejected n s e h
example (n : Nat) (s : State) (h : s.watch > 0) :
    (step n s .finishWatch).1.completed = s.completed + 1 ∧
    (step n s .finishWatch).1.watch + 1 = s.watch := finish_watch n s h
example (n : Nat) (s : State) (h : s.draining = true) :
    step n s .unary = (s, .unavailable) ∧ step n s .watch = (s, .unavailable) := drain_blocks n s h
example (n : Nat) (s : State) :
    (step n s .close).2 = .ok ↔ s.draining = true ∧ s.unary = 0 ∧ s.watch = 0 := cleanup n s

private def decision : Decision → String
  | .allowed => "allowed"
  | .unauthenticated => "unauthenticated"
  | .denied => "permission_denied"

private def reply : Reply → String
  | .ok => "ok"
  | .overloaded => "resource_exhausted"
  | .unavailable => "unavailable"
  | .busy => "busy"

def main : IO Unit := do
  let slots := [("missing", Slot.missing), ("empty", .empty), ("invalid", .invalid), ("valid", .valid)]
  for (l, listener) in slots do
    for (k, count) in slots do
      let result := match configure listener count with
        | .explicit => "1"
        | .fallback => "32"
        | _ => "reject"
      IO.println s!"config\t{l}\t{k}\t{result}"
  let ids : List (String × List (Option String)) :=
    [("app", [some "app"]), ("metrics", [some "metrics"]), ("missing", []),
     ("duplicate", [some "app", some "app"])]
  for trust in [true, false] do
    for (label, names) in ids do
      IO.println s!"identity\t{trust}\t{label}\t{decision (check trust names ["app"])}\t{decision (check trust names ["metrics"])}"
  -- A drain requests cancellation. Wait for finishWatch before observing the
  -- next occupancy. Count only a delivered completion, never the signal.
  let mut s : State := {}
  let events : List (String × Event) := [
    ("watch", .watch), ("watch", .watch), ("unary", .unary), ("unary", .unary),
    ("finishUnary", .finishUnary), ("unary", .unary), ("drain", .drain),
    ("finishWatch", .finishWatch), ("unary", .unary), ("watch", .watch),
    ("finishUnary", .finishUnary), ("close", .close), ("close", .close)]
  for (name, event) in events do
    let (next, result) := step 1 s event
    s := next
    IO.println s!"step\t{name}\t{reply result}\t{s.unary}\t{s.watch}\t{s.completed}\t{!s.draining}"
