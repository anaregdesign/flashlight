import WorkerScheduling

open Flashlight.WorkerScheduling

def emit (done : List Nat) : List (List Nat) → IO Unit
  | [] => IO.println s!"{done.length}\t0\t{batchesMayAck []}"
  | batch :: pending => do
      IO.println s!"{done.length}\t{(batch :: pending).flatten.length}\t{batchesMayAck (batch :: pending)}"
      emit (done ++ batch) pending

def main : IO Unit := emit [] [[0, 1], [2]]
