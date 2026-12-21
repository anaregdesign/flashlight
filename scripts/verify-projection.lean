import Hosting
open Hosting.Worker ServerConfig

example (a b : Slot) : accepts a b = true ↔
    (a = .valid ∧ b = .missing) ∨ (a = .missing ∧ b = .valid) := exclusive a b
example (s : Stage) : (advance s .start).2 = true ↔ s = .fresh := start_iff s
example (s : Stage) (e : Action) :
    advance s .close = (.released, true) ∧ (advance .released e).1 = .released := closed s e
example (s : Stage) (es : List Action) :
    starts s es ≤ if s = .fresh then 1 else 0 := at_most_once s es
example (cs ds : List String) (c d g : String) :
    permits cs ds c d g = true ↔ c ∈ cs ∧ d ∈ ds := access_iff cs ds c d g
example (cs ds : List String) (c d g h : String) :
    permits cs ds c d g = permits cs ds c d h := group_independent cs ds c d g h

def main : IO Unit := do
  let slots := [("missing", Slot.missing), ("empty", .empty), ("invalid", .invalid), ("valid", .valid)]
  for (p, principal) in slots do
    for (q, partition) in slots do
      IO.println s!"config\t{p}\t{q}\t{accepts principal partition}"
  for who in ["alpha", "beta"] do
    for caller in ["alpha", "beta"] do
      for db in ["alpha", "beta"] do
        for group in ["", "shared"] do
          let allowed := permits [who] [who] caller db group
          IO.println s!"access\t{who}\t{caller}\t{db}\t{group}\t{allowed}"
  let traces : List (String × List Action) :=
    [("early", [.close, .start, .close]),
     ("active", [.start, .start, .close, .close, .start]),
     ("returned", [.start, .finish, .start, .close, .close])]
  for (label, events) in traces do
    let mut s := Stage.fresh
    for event in events do
      let (next, ok) := advance s event
      s := next
      let name := match event with
        | .start => "start"
        | .finish => "finish"
        | .close => "close"
      IO.println s!"step\t{label}\t{name}\t{ok}\t{decide (s = .running)}\t{decide (s = .released)}"
