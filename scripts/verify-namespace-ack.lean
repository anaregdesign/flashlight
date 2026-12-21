import Namespace
open Flashlight.Naming

def main : IO Unit := do
  for n in [0, 1, 64] do
    for owner in [false, true] do
      for finished in [false, true] do
        for uncertain in [false, true] do
          IO.println s!"{n}\t{owner}\t{finished}\t{uncertain}\t{canAck n owner finished uncertain}"
