# Storage contracts

These rules apply to Hitch replies, change delivery and projection admission.
The [namespace design](database-design.md), [change feed](changes.md) and
[governor](governor.md) share this Glossary. Code spans preserve exact identifiers.
The last column lists ambiguous or obsolete wording to avoid in these rules.

## Glossary

| ID | Term | Meaning | Lean | Go | Avoid |
| --- | --- | --- | --- | --- | --- |
| A1 | physical Put | A Hitch mutation that writes bytes, including a deletion marker or manifest. | `Operations.decision` | `hitch.Mutation_PutValue` | storage put |
| A2 | revision | Opaque nonempty bytes in a successful Hitch reply for a transaction containing a physical Put. | `Reply.applied` | `Applied.Revision` | version stamp |
| A3 | failed check | A guard rejected by Hitch. Its zero-based index is below the number of submitted guards. | `Reply.rejected` | `ConditionFailed.CheckIndex` | rejected key |
| A4 | definite conflict | A failed check or explicit transaction conflict confirming that the transaction did not commit. | `Outcome.notApplied` | `document.ErrConflict` | definite condition failure |
| A5 | unknown commit outcome | The transaction may or may not have committed. A lost or inconsistent reply cannot justify replay. | `Outcome.unknown` | `document.ErrUnknownCommit` | uncertain Apply outcome |
| D1 | document key | Collection and ID of 1–64 and 1–256 bytes respectively. Each byte must be an ASCII letter, digit or one of `._~-`. | `Watch.validKey` | `document.Key.Valid`, `sdk.validChangeName` | change key |
| D2 | event credit | Sum of the encoded sizes of all Hitch events including unknown fields, excluding the envelope. Limits are 128 KiB for Watch and 256 KiB for projection. | `Watch.validCredit` | `proto.Size`, `OutstandingBytes` | payload credit |
| D3 | delivery | One frame carrying a range of changes for one partition. | `Watch.Step.offer` | `sdk.Delivery` | change page |
| D4 | ACK | Request to advance the durable cursor after handling a complete delivery. | `Watch.Step.ack` | `AckChanges` | confirmation |
| G1 | cooldown | One second from release after the latest conflict, measured in monotonic nanoseconds. The end is exclusive. | `Governor.finish` | `Gate.Release` | cool-down |
| G2 | minimum interval | Required time between attempt starts, configured from zero to one second inclusive. | `Governor.spacing` | `Config.MinInterval` | minimum delay |
| G3 | reduced limit | Admit one attempt at a time, with at least 10 ms between starts. Existing permits drain. | `Governor.limited_grant` | `Gate.snapshot` | slow mode |
| G4 | feedback | Optional foreground Apply latency sample. A future timestamp, age above 30 seconds, invalid sample or latency above budget requires the reduced limit. | `Governor.fast` | `sample.status` | latency hint |

## Apply

Validate the reply against the submitted transaction. A successful reply
has a revision if and only if there is a physical Put. A failed check
establishes a definite conflict. A missing or contradictory reply leaves
an unknown commit outcome. Never replay that transaction.

A definite conflict permits a fresh foreground read and preparation, up to
three submissions in total. Initialization reports an existing manifest
on a failed check. Projection requires fresh admission before retry.

## Delivery

The Server verifies that event credit equals `OutstandingBytes` and
does not exceed 128 KiB for Watch or 256 KiB for projection. The Go SDK
validates every document key in the delivery before calling a handler.
Reject the entire delivery on either failure, without an ACK.

## Admission

At every start, including a retry, recheck cooldown and feedback.
During cooldown or with unhealthy feedback, enforce the reduced limit.
Keep a longer configured minimum interval. A valid sample remains fresh
through 30 seconds of wall time. Reject future timestamps.

## Verification

Run from the repository root with the pinned Lean toolchain and Go.

```sh
(cd formal && lake build && lake env lean -DwarningAsError=true Verify.lean)
python3 formal/check-contracts.py
sh formal/check-negative.sh
sh formal/verify-differential.sh
go -C sdks/go test -race ./...
go -C server test -race ./...
```

1. Boundary tests exercise valid and invalid replies, timestamps, document keys,
   event credit, startup settings and feedback. The model takes encoded
   event sizes as inputs. Go sizes the actual Protobuf events.
2. `reply_retry_iff` and `malformed_reply_stops` connect reply classification
   to the retry rule. `checked_offer` and `safe_trace` cover the 128 KiB
   Watch path. `limited_grant` and `conflict_retry_boundary` constrain
   reachable admissions under cooldown or unhealthy feedback.
3. [Differential testing](../formal/Differential.lean) emits fresh inputs
   and expected values from Lean. Go compares 274 keys in each of the SDK
   and Server, 12 credit cases, 12 clocks, 26 foreground and projection
   decisions including submission counts, 10 configurations and
   48 snapshots after a conflict. Fixtures isolate the Hitch transport.
4. `TestApplyConflictAndMalformedDecision` interleaves a peer write
   before the response. `TestWatchChecksWholeDeliveryBeforeHandling` and
   `TestEncodedDeliveryCredit` check that rejected input has no effects.
   `TestConflictRetryBoundary` observes the next start under virtual time.
   `TestParallelBatchesJoinUnknownOutcomeBeforeRedelivery` and
   `TestRebuildUnknownSubdivisionPreservesCheckpoint` cover concurrent
   failures, redelivery and interrupted checkpoint processing.

The [proof audit](../formal/Verify.lean) checks every model source under
`formal/` against loaded modules and checks required theorems by name.
Only `propext`, `Classical.choice` and `Quot.sound` may appear as axiom
dependencies. Isolated negative tests introduce a missing module, an
explicit axiom and `sorryAx`. CI runs the verifier and differential
driver directly. Both tools are outside the audited models.

The proofs assume atomic guarded Hitch transactions, correctly encoded
inputs, monotonic scheduling and durable processing before ACK. Tests
sample Go behavior under controlled faults. They do not establish full
implementation equivalence, crash durability or scheduler fairness.
