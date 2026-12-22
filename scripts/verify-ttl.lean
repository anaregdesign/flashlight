import DocumentTTL

open Flashlight Flashlight.DocumentTTL Flashlight.DocumentTTL.Examples

-- Every trace begins with an ordinary Put. The page can be stale by
-- the time the collector validates a candidate and submits its Delete.
def main : IO Unit := do
  let clocks := [minTime - 1, minTime, -1, 0, 9, 10, maxTime, maxTime + 1]
  for deadline in [none, some minTime, some (-1), some 0, some 10, some maxTime] do
    let metadata : Metadata := ⟨deadline.isSome, deadline⟩
    let first := applyChange empty (.put metadata) 2
    for scan in clocks do
      let candidate := observe scope 1 scan (first 1).record
      for edit in ["same", "renew", "clear", "delete", "recreate"] do
        let current := match edit with
          | "renew" => applyChange first (.put ⟨true, some 20⟩) 3
          | "clear" => applyChange first (.put ⟨false, none⟩) 3
          | "delete" => applyChange first .delete 3
          | "recreate" => applyChange (applyChange first .delete 3) (.put metadata) 1
          | _ => first
        for validation in clocks do
          for outcome in [Outcome.committed, .unknown false, .unknown true] do
            let a := { attempt with now := validation, hint := candidate.getD hint, outcome := outcome, size.checks := 2 }
            let submitted := candidate.isSome && (plan index current a).isSome
            let final := if candidate.isSome then step index current a else current
            let status := match outcome with
              | .unknown true => "lost"
              | .unknown false => "aborted"
              | _ => "ok"
            let result := final 1
            let notice := candidate.isSome && !(changes index (fun _ => true) current a 1).isEmpty
            let expiry := deadline.map toString |>.getD "-"
            IO.println s!"{expiry} {scan} {edit} {validation} {status} {submitted} {(visible result.record).isSome} {lastTime result.record} {result.entries.length} {notice}"
