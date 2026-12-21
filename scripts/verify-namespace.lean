import Namespace
open Flashlight.Naming

def main : IO Unit := do
  let names := ["", "flint", "a-b2", "1a", "a_b", "a.b", "Flint", "flashlight.flint",
                "prod.app.flashlight.main", "é", "a ", " a", "z9-", "-", "a--b"]
  for name in names ++ ((List.range 66).map fun n => String.ofList (List.replicate n 'a')) do
    IO.println s!"{name}\t{(resolve name).getD "-"}"
