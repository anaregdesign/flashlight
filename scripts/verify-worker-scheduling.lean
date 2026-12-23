import WorkerScheduling

open Flashlight.WorkerScheduling

def cases : List (String × Option String) := [
  ("missing", none),
  ("ttl", some "ttl"),
  ("projection", some "projection"),
  ("ttl,projection", some "ttl,projection"),
  ("projection,ttl", some "projection,ttl"),
  ("empty", some ""),
  ("trailing-empty", some "ttl,"),
  ("leading-empty", some ",ttl"),
  ("duplicate-ttl", some "ttl,ttl"),
  ("duplicate-projection", some "projection,projection"),
  ("unknown", some "unknown"),
  ("wrong-case", some "TTL"),
  ("whitespace", some " ttl")
]

def main : IO Unit := do
  for (label, value) in cases do
    let result := selectedByDefault value
    let answer := match result with
      | some .ttl => "ttl"
      | some .projection => "projection"
      | some .both => "both"
      | none => "reject"
    IO.println s!"{label}\t{answer}"
