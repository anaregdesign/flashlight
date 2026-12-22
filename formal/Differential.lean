import Lean
import Assignment
import Governor
import Operations
import Watch

open Lean Flashlight.Projection.Operations Flashlight.Projection.Governor

/- Emit each input next to the result of running the checked model. The Go
   tests observe production code via its package interfaces and test fixtures. -/
private def keyCases : List Json :=
  let ascii := (List.range 128).map fun n => String.singleton (Char.ofNat n)
  let lengths := [64, 65, 256, 257].map fun n => String.ofList (List.replicate n 'a')
  let names := ascii ++ lengths ++ ["", "é", "商品", "a/b", "._-~"]
  names.flatMap fun s =>
    [("x",s), (s,"x")].map fun (collection, id) =>
      Json.mkObj [("collection", toJson collection), ("id", toJson id),
        ("valid", toJson (Flashlight.Watch.validKey collection id))]

private def creditCases : List Json :=
  [false, true].flatMap fun worker =>
    let cap := if worker then 262144 else 131072
    [(cap,cap), (cap-1,cap), (cap+1,cap+1), (cap+1,1), (cap,0), (cap-1,cap-1)].map
      fun (actual, declared) =>
        Json.mkObj [("worker", toJson worker), ("actual", toJson actual),
          ("declared", toJson declared),
          ("valid", toJson (Flashlight.Watch.validCredit [32768, actual-32768] declared cap))]

private def clockCases : List Json :=
  let lo := Flashlight.minTime
  let hi := Flashlight.maxTime
  [(lo-1,lo-1), (lo,lo-1), (lo,lo), (-1,-2), (0,-1), (0,0), (0,1),
    (0,hi-1), (0,hi), (hi,hi-1), (hi,hi), (hi+1,0)].map fun (wall, prior) =>
      Json.mkObj [("wall", toJson wall), ("prior", toJson prior),
        ("assigned", toJson (Flashlight.nextTime wall prior))]

private def decisionCases : List Json :=
  [("foreground",true,1), ("foreground",false,1),
   ("projection",true,3), ("projection",false,2)].flatMap fun (path, puts, checks) =>
    let replies := [Reply.applied true, .applied false, .absent] ++
      ([0, checks-1, checks, checks+1].eraseDups.map Reply.rejected)
    replies.map fun r =>
      let (tag, arg) := match r with
        | .applied b => ("applied", b.toNat)
        | .absent => ("absent", 0)
        | .rejected i => ("failed", i)
      let result := match decision puts checks r with
        | .success => "success"
        | .retry => "retry"
        | .unknown => "unknown"
        | _ => "unexpected"
      Json.mkObj [("path", toJson path), ("puts", toJson puts), ("checks", toJson checks),
        ("tag", toJson tag), ("arg", toJson arg), ("result", toJson result)]

private def configCases : List Json :=
  let configs : List Config := [⟨4,16,80,0⟩, ⟨1,1,5,1000000000⟩, ⟨1,1,5,1000000001⟩,
    ⟨0,16,80,0⟩, ⟨5,16,80,0⟩, ⟨1,0,80,0⟩, ⟨1,17,80,0⟩, ⟨4,16,19,0⟩, ⟨4,16,20,0⟩, ⟨4,16,81,0⟩]
  configs.map fun c =>
    Json.mkObj [("concurrency", toJson c.concurrency), ("batchKeys", toJson c.batchKeys),
      ("workMiB", toJson c.workMiB), ("interval", toJson c.interval),
      ("valid", toJson (decide (Valid c)))]

private def policyCases : List Json :=
  let c : Config := ⟨4,16,80,0⟩
  let s := finish (start ⟨0,none,0⟩ 0) true 1
  [2,10000000,1000000000,1000000001].flatMap fun now =>
    [99,100,30100,30101].flatMap fun wall =>
      [0,1,2].map fun latency =>
        let slow := reduce s now (.reading 100 latency) wall 1
        Json.mkObj [("now", toJson now), ("wall", toJson wall), ("latency", toJson latency),
          ("limit", toJson (limit c slow)), ("interval", toJson (spacing c slow))]

open Flashlight.Projection.Assignment in
private def scaleCases : List Json :=
  [0, 1, 255, 256, 257, 8192, 131072, 131073].flatMap fun n =>
    [0,1,2].flatMap fun revision =>
      [0,1,2].flatMap fun actual =>
        [n,n+1].flatMap fun observed =>
          [false,true].map fun same =>
            Json.mkObj [("count",toJson n), ("revision",toJson revision),
              ("actual",toJson actual), ("observed",toJson observed), ("same",toJson same),
              ("accepted",toJson (acceptsLayout n revision observed actual same)),
              ("page",toJson (pageEnd 256 n))]

def main : IO Unit :=
  IO.println (Json.mkObj [("scale",toJson scaleCases), ("keys", toJson keyCases), ("credits", toJson creditCases),
    ("clocks", toJson clockCases), ("decisions", toJson decisionCases),
    ("configs", toJson configCases), ("policies", toJson policyCases)]).compress
