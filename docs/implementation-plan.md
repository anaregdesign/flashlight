# Flashlight Initial Release Plan

The [database design](database-design.md) defines the behavior of the single-node release. This plan sequences the work and its verification.

| Step | Deliverable | Verification |
| --- | --- | --- |
| 1. Protobuf contract | Define keys, original JSON bodies, opaque revisions, and the unary DocumentService in `flashlight.v1`. Generate Go messages and Connect clients and handlers with Buf. Keep the schema, Buf configuration, and generated Go code in the `pb/` module. | Buf lint and format checks pass. Regenerating the files produces the same output. |
| 2. Go core and Tarp store | Validate requests in the Go core. Define the storage interface there. Use Tarp snapshots for ordered reads and a single atomic batch for conditional writes. | Verify cross-collection rollback, revision conflicts, ordering, and persistence on reopen. |
| 3. Connect server | Wire the generated adapter and Tarp store through `server/cmd/flashlight`. Apply request and response limits and return a typed detail for an unknown commit outcome. | Exercise Get, List, and Write through the generated client, including concurrent writes and a page constrained by response bytes. |
| 4. Recovery tools | Add offline backup and restore commands. Verify recovery from interruption around durable commit and document the restart procedure. | Restore a verified backup into a new directory and check the recovered state. |
| 5. Flint integration | Bind Flint's code consumption, email reservation, and session generation workflows to Flashlight. | Run two Flint instances against one database and verify continuation after one Flint instance stops and single consumption under concurrent exchange. |

Evaluate leaderless replication after the single-node contract and Flint integration have been verified. Keep storage and transport types out of the Go application core so the replicated store can implement the same interface.
