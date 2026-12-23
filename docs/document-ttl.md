# Document TTL

[Issue #151](https://github.com/anaregdesign/flashlight/issues/151) adds
physical cleanup to the existing [conditional Delete](service-client-release.md#query-and-apply-update-time-checks)
contract at `12e0964`. An ordinary timestamp field continues to have no effect on its own.

## Glossary

The [Namespace](namespace.md#glossary) and [storage](storage-contracts.md#glossary)
terms apply, including FN02, FN04, A2, A4, A5 and D1. The
[Document rules](database-design.md) define Put, Delete, Apply and indexes.
Lean names refer to [DocumentTTL](../formal/DocumentTTL.lean).

| ID | Term | Meaning | TTL |
| --- | --- | --- | --- |
| DT01 | Document TTL | Optional storage cleanup of disposable Documents. The application controls access independently. | 01–04 |
| DT02 | scope | One Namespace, uninterrupted history, Collection and policy generation. A restore or policy replacement changes this tuple. See `Scope`. | 01, 02, 04 |
| DT03 | selected | The application explicitly permits disposal of this live Document. The policy must also be enabled for cleanup. See `Metadata.selected`. | 01, 02 |
| DT04 | deadline | Optional absolute Unix time in signed microseconds. Earliest permissible cleanup sample, inclusive. See `Metadata.deadline`. | 01, 02 |
| DT05 | version | Exact live `update_time` for this document key and history. Distinct from the Hitch revision. See `Document.updated`. | 02, 03 |
| DT06 | candidate | A hint holding the scope, Document ID, version and deadline. See `Candidate`. | 01–04 |
| DT07 | eligible | A selected live Document in an enabled scope with a valid deadline at or before the clock sample. See `Eligible`. | 01–03 |
| DT08 | deletion marker | Persistent primary record retaining the last live version after Delete. See `Stored.marker`. | 02–04 |
| DT09 | pass | One bounded read of physical keys and at most one guarded submission per key. See `page`. | 04 |
| DT10 | cursor | Scope and last consumed physical Document ID, exclusive on resume. See `Cursor`. | 04 |
| DT11 | clock sample | Trusted Unix time in the same range and unit as the deadline. See `Attempt.now`. | 01, 02 |
| DT12 | policy generation | Identity of a fixed cleanup configuration, including whether cleanup is enabled. See `Scope.policy` and `Scope.enabled`. | 02 |
| DT13 | publication obligation | Durable requirement to emit a change for a Collection enrolled in the change feed. See `Projection.obligations`. | 03 |
| DT14 | snapshot | Common read point across all keys and pages. The model permits different inputs on every call to `page`. | 04 |

## Requirements

**TTL-01** The application selects only disposable data.
At initialization set `FLASHLIGHT_TTL_COLLECTIONS='["sessions"]'`
or pass the distinct Collection names to `hitchstore.Initialize` after
the change feed. A missing or empty list disables cleanup. Use manifest
version 5 for that case and version 6 for a nonempty policy. Reject a
mismatched version. Policy generation equals the fresh history identifier.
To change policy, provision a new dedicated Keyspace and transfer data
explicitly after fencing old writers and collectors. Preserve the source.

A full Put selects a Document by supplying `Put.expire_time` as an exact
microsecond Timestamp. Reject this metadata in a disabled Collection,
with an update mask or with a sub-microsecond value. Omitting it from a
full Put clears selection. A patch preserves current selection. Reads
include `Document.expire_time` even under an empty mask. See
[Go operations](../sdks/go/README.md#select-a-document-for-cleanup).

Require both an enabled scope and explicit selection on the Document. An unselected
Document, a disabled scope, a missing or malformed deadline, a missing
Document and a deletion marker yield no candidate. Use the same range
as `update_time`, from `-62135596800000000` through `253402300799999999`.
At a clock sample of 9, a deadline of 10 is still in the future. At 10 and 11
the selected Document is eligible. Fail closed on clock failure.

Reads continue to expose the Document until Delete takes effect. The
application must deny expired access on time even if cleanup stops.
Keep records with outstanding business obligations outside Document TTL.
Flashlight performs no application callback, broker operation or
product-specific policy lookup.

**TTL-02** Treat a page or stale replica as a source of hints. Read the
current primary and take a new clock sample before submission. Require an
eligible Document with exactly the candidate's scope, Document ID,
version and deadline. Fence the scope through validation and guard the
observed revision in Hitch. The collector reads the primary and the
manifest in one BatchGet without assuming a shared snapshot. Compare the complete manifest with the one loaded at
startup. Guard both revisions in the same transaction. On a mismatch
discard the candidate. A change between read and validation must invalidate the plan. Never reuse a
scope across restore. Use a fresh policy generation for every policy change.

With version 2 and deadline 10, renewal to deadline 20 defeats the old
candidate even at time 20. If one collector deletes version 2, a second
finds a deletion marker or a failed guard. Recreating the same document
key and deadline with the clock rolled back to 1 gives version 3.
A deadline check alone would delete this replacement.

**TTL-03** Submit one ordinary Delete with the exact version in a guarded
Apply in the dedicated Keyspace. Apply the [transaction limits](database-design.md)
including guards and any publication. Reject the whole operation on
overflow. For example, 128 mutations plus one guard exceed the limit.
Replace the primary with a deletion marker, remove synchronous index
rows and, for an enrolled Collection, commit one publication obligation
for the Delete in the same decision. Leave other keys untouched.
A rejected operation changes nothing and creates no obligation. [Change delivery](changes.md)
and asynchronous index updates can lag.

Consume the candidate on submission. On an unknown commit outcome stop
that attempt and discard its plan. Either the complete decision took
effect or nothing did. Start fresh work only from a new primary read.
Seeing a deletion marker suppresses another Delete. An unchanged eligible
Document allows a new guarded decision. Neither observation identifies
a past transaction. Never replay the old request, even after restart.

**TTL-04** Give each pass a positive physical key budget.
`direct.Config.CollectTTL` enables TTL collection. Opening
the Runtime starts no TTL work. Registering selected TTL workers adds one
serial Camp Task across all registered Namespaces when at least one
Collection is enrolled, and zero Tasks otherwise. The first pass is due one
second after the pool starts. Rotate through enabled Collections with one
second between pass completions, a timeout of ten seconds and a budget of 32
physical keys per pass. Check the deadline again when a Task runs so a pool
wake cannot start a scan early. A transient failure still schedules the next
pass one second after completion. The Task reserves one Worker, no Receiver
and 17 MiB for 32 maximum size Hitch records, keys and framing. Stop and
join the pool before closing its Runtime. The standalone Server and hosted
workers use the same registration path. An RPC Runtime starts
no product Tasks.

A manual caller can use `Store.TTLCollectors` and `Collector.Pass` with
a budget from 1 through 128. Serialize calls per cursor. Consume at most
one transport page each time. Keep a continuation across empty transport
pages. Advance the cursor before submitting so a failure does not block
the following keys. A scope mismatch clears the cursor.

Seek strictly after the cursor in one scope. Count every consumed key, including a
deletion marker or an ineligible Document, against the budget. Limit
each to one candidate and at most one submission. Return control after
the pass. Resume from the last consumed key. Discard pending work and
the cursor on restart or scope mismatch. At confirmed end of the range,
clear the cursor and schedule another pass from the beginning. An empty
transport page with a continuation does not establish the end.

Pages share no snapshot. With budget one, consume key 2, then insert
key 1. The remaining range is empty. The next walk starts at key 1.
Eventual collection needs a clock that reaches the deadline, repeated
fair visits to the key, available storage, an admissible transaction
and a stable eligible version long enough to commit. There is no
guaranteed deletion latency or guarantee of reclaiming deletion marker bytes.

## Verification

The [verification record](verification.md#document-ttl) links the proofs,
the implementation comparisons and the remaining assumptions.
