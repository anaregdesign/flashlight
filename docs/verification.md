# Flashlight verification record

## Scope

Read the [service contract](specification.md) and [application identity rules](authentication.md)
with the evidence at the same revision.

## Requirements and evidence

| Requirements | Lean or structural check | Executable evidence |
| --- | --- | --- |
| GO-01 to GO-06 | [ClientParity](../formal/ClientParity.lean) models selected traces. | [Client checks](../scripts/check-client-parity.sh) and live calls |
| CFG-01 to CFG-07 | [Configuration](../formal/Configuration.lean) classifies settings and routes. | [Loader checks](../scripts/check-environment.sh) |
| AUTH-01 | [Authentication](../formal/Authentication.lean) proves `exact`, `unauthenticated`, `ambiguous` and `header_independent`. | [TestAuthenticationVectors](../server/internal/httpserver/identity_contract_test.go) |
| AUTH-02 | `allowed_iff` and `closed` characterize membership and empty grants. | [Live TLS checks](../scripts/check-hitch.sh) |
| AUTH-03 | `direct_parity` compares decisions given the same identity and grant. | [Direct and Remote calls](../sdks/go/direct) |
| MET-01 to MET-04 and OPS-01 to OPS-02 | [ServiceOperations](../formal/ServiceOperations.lean) models the vocabulary and probe outcomes. [HP-01 to HP-04](prometheus.md#health-probes) include 60 Lean cases and separate lifecycle tests. | [Scrape and probe checks](../scripts/check-operations.sh) |
| DOC-01 | Check the service and verification sections in order. | [Document checks](../scripts/check-specification.py) |
| DOC-02 | Check requirement links, IDs and missing sections. | [CI](../.github/workflows/ci.yml) |
| DOC-03 | Check README sections and links to the shared contracts. | [README](../README.md) |

## Verification commands

Run from the repository root with the pinned Lean and Go toolchains.
The live fixture also needs Docker.

```sh
(cd formal && lake build && lake env lean -DwarningAsError=true Verify.lean)
scripts/check-client-parity.sh sdks/go/direct
scripts/check-environment.sh
scripts/check-ttl.sh
scripts/check-operations.sh
scripts/check-authentication.sh
scripts/check-modules.sh
scripts/check-hitch.sh
```

## Verification boundary

- **Proven** — The listed decision rules hold for the modeled inputs. The [authentication audit](../scripts/verify-authentication.lean) checks theorem types and assumptions.
- **Tested** — Go evaluates 21 identity vectors from Lean and additional malformed URI cases. Live calls exercise the TLS listener, grants and metrics.
- **Assumed** — The TLS stack verifies the chain, Go parses certificate fields, the operator provisions the intended trust roots and the Direct host authenticates the caller.
- **Unverified** — The Lean model does not prove TLS, URI parsing, the complete Go implementation, application policy or deployment correctness.

## Product evidence

The [storage verification record](storage-contracts.md#verification)
lists the checks for storage behavior. Follow [the model](../formal/Flashlight.lean),
[the audit](../formal/Verify.lean) and [the differential checks](../formal/verify-differential.sh)
for the claims and their executable cases. See [operations](operations.md)
for deployment checks and [the client release guide](service-client-release.md)
for compatibility checks.

### Hosting evidence

[Issue #141](https://github.com/anaregdesign/flashlight/issues/141) starts at
`e77bab7`. Reproduce each row at the checkout reported by `git rev-parse HEAD`.
[Hosting.lean](../formal/Hosting.lean) models classified inputs and a bounded
service. [The signature and trace runner](../scripts/verify-hosting.lean)
checks types and produces the [Go cases](../server/cmd/flashlight/testdata/hosting.tsv).
The project audit checks theorem dependencies and model coverage.
[The operations gate](../scripts/check-operations.sh) fails for a missing
or skipped contract test. Run the module and live checks above for both
Hitch routes. CI records the tested commit and the result of each command.

| Contract | Proven in Hosting | Tested in Go | Assumed | Unverified by this model |
| --- | --- | --- | --- | --- |
| FL-HOST-01 | `settings` characterizes presence and slot acceptance. | `TestHostingConfiguration` compares 16 pairs. `TestCommandExamples` exercises both routes. | Raw input classification matches CFG. | All possible environment strings. |
| FL-HOST-02 | `access` requires product trust, one valid identity and an exact grant. | `TestHostingTrust` checks 8 real mTLS cases with two CAs, rejected writes and protected scrapes. | The TLS stack validates verified chains. | Certificate implementation and operator policy. |
| FL-HOST-03 | `unary_available`, `watch_available` and `safe_trace` bound independent pools after each step. | `TestDocumentAdmissionRejectsBeforeDecoding`, `TestWatchSaturationLeavesUnaryACKAvailableAndDrainCancels` and `TestExternalHost` check rejection and ACK progress. | Slot acquisition and drain are serialized. | Scheduler fairness and throughput. |
| FL-HOST-04 | `drain_blocks` and `finish_watch` cover refusal and slot release. | `TestSlowWatchWriterHasPerWriteDeadlineAndReleasesSlot` and `TestWatchFlushDeadline` advance a test clock. | The writer honors deadlines. | Network delivery time. |
| FL-HOST-05 | `rejected` preserves the state and `finish_watch` records one completion. | `TestMetricContract`, `TestApplyFeedback` and `TestHostingTrace` check samples and 13 ordered steps. | Modeled admitted calls reach dispatch. | Production scrape timing. |
| FL-HOST-06 | `cleanup` and `recovered` cover safe storage release and repeated close. | `TestServeClosesStorageOnBindFailure`, `TestHostingTrust` and the external consumer check failure cleanup, repeated close and redelivery. | Hitch retains unacknowledged changes. | Arbitrary crash schedules. |

The disposable [external consumer](../scripts/hosting/consumer_test.go)
is built with `GOWORK=off` and explicit local sources in a temporary module.
It uses all eight RPCs and compares the same data, error codes and scrape
families with a standalone Server. This is pre-release evidence. After
publication, test the tags in a fresh module with `GOWORK=off` and no
`replace`. Record that result in the release checks separately.

### Projection hosting evidence

[Issue #143](https://github.com/anaregdesign/flashlight/issues/143) extends
`29dc467`. The [contract](hosting.md#hosting-a-projection-worker) covers
explicit worker startup and its access boundary. The model observes close
after joining. The Go race test pauses the worker during that interval.

| Contract | Proven in Hosting.Worker | Tested in Go | Assumed | Unverified by this model |
| --- | --- | --- | --- | --- |
| FL-EVT-01 | `exclusive`, `start_iff`, `at_most_once` and `closed` characterize assignments, single use and final release. | `TestProjectionValidation`, `TestProjectionContract`, `TestProjectionStartCloseRace` and `TestProjectionCloseWaitsForFailure` cover invalid settings, shutdown during work, concurrent close and unknown commit propagation. | The existing [assignment](../formal/Assignment.lean) and [processing](../formal/Pipeline.lean) rules still apply. | Thread scheduling, cancellation latency and unbounded retries. |
| FL-EVT-02 | `access_iff` and `group_independent` require the caller and namespace to belong to the same Runtime regardless of Group. | `TestProjectionContract` varies caller, namespace and Group across two registries. `TestHostingTrust` checks the inbound identities. | The host selects the correct Runtime and distinct Hitch credentials. | Deployed operator grants. |
| FL-EVT-03 | The [runner](../scripts/verify-projection.lean) checks the above signatures and emits [45 observations](../server/hosting/testdata/projection.tsv). | The operations gate compares 16 assignment pairs, 16 access cases and 13 steps across three traces. `TestExternalHost/projection` checks two stopped-worker writes, managed catch-up, context cancellation, close and reopen with three Stores on both routes. | Hitch persists the protected Group. | Crash at every possible ACK boundary. |

Run `python3 scripts/check-hosting.py --inventory` to classify the entire
hosting contract, including both glossary tables, identifiers and units.
Run the [module checks](../scripts/check-modules.sh) for race detection.
For a published Server tag the image job sets `FLASHLIGHT_HOST_VERSION`
to the module version and repeats both fixture runs with a fresh external
consumer. Its module graph must contain no replacements.

For resumable hosted projection batches, `WorkerScheduling` proves that
completion and subdivision preserve the abstract ordered keys and that a
nonempty pending queue blocks ACK. `TestProjectionSubdivisionYieldsControl`,
`TestProjectionBatchesResumeAfterAdmission`,
`TestHostedProjectionResumesBatchesBeforeACK`, and
`TestManagedProjectionRechecksFenceBeforeResuming` test scheduling, ACK, and
fencing separately. The model does not prove the Go queue refinement or
storage effects. A three-key, two-batch trace is compared against an executable
Lean oracle for both static and managed hosted projection; this is not an
exhaustive trace comparison.

### Namespace evidence

[FL-NS-01 to FL-NS-05](namespace.md) use the Flashlight-specific
[Lean model](../formal/Namespace.lean). Run `scripts/check-environment.sh`
after building the models. The CI gate replays the module with
`leanchecker`, regenerates both oracles and checks production Go paths.

| Scope | Evidence | Boundary |
| --- | --- | --- |
| FL-NS-01 and FL-NS-02 | `encode_exact`, `exact_bytes`, `no_collision`, `distinct` and `selected_iff` establish the exact ASCII encoding, 64-byte bound, injectivity and registry lookup in Lean. `TestNamespaceOracle` compares 81 inputs with Go. | The proof is about logical strings and accepted declarations. Generated Protobuf, TypeScript and Go transports are tested. |
| FL-NS-03 | The live peer and public host tests check same-ID isolation, indexes, replica continuations, crossed List and Query tokens and rejection of a crossed change ACK with durable redelivery. | Hitch enforces token and assignment fences. No proof of the transport or Hitch implementation. |
| FL-NS-04 | `ack_iff` and 24 oracle cases check the ACK gate. `TestManagedFence` changes principal, consumer, generation, history and policy. `TestNamespacePoolBounds` compares one and ten registrations using a fake clock. Both observe one receive goroutine, one stream, one control, zero idle and one busy worker, a queue limit of one and 21,233,664 reserved bytes. Cancellation returns all active charges to zero. | The test uses an in-memory feed. One shared client per projection handle and deadlines scoped to active Steps are construction properties. Actual connection counts, timer allocations, byte-level RSS, throughput and fairness under arbitrary failures are unverified. |
| FL-NS-05 | `scripts/check-hitch.sh` exercises fresh initialization, refusal of populated or inaccessible destinations, durable restart, worker replacement, rebuild and external hosting against three Stores on each route. | Recovery assumes durable Hitch state. The server checks the manifest's feed definition. The projection principal checks the protected Group policy and cursor on opening. |

### Document TTL

[Issue #151](https://github.com/anaregdesign/flashlight/issues/151)
adds [Document TTL](document-ttl.md) to `12e0964`.
[DocumentTTL.lean](../formal/DocumentTTL.lean) imports the existing
Apply and projection models. Run the Lean build and audit above, then
`(cd formal && lake env leanchecker -v DocumentTTL && sh check-negative.sh)`.
[Verify.lean](../formal/Verify.lean) checks the decision and successful
Delete signatures independently of the proof bodies.

| Requirement | Proven in the model | Executable Lean cases |
| --- | --- | --- |
| TTL-01 | `observe_iff` characterizes eligibility in both directions. | `boundary` covers equality, early and late samples, disabled policy, absent or invalid deadline and missing selection. |
| TTL-02 | `plan_iff` requires exact live identity, scope, time, revision match and size admission. `replacement_safe` uses the prior live or marker time across a Put. | `stale_replica`, `concurrent_collectors` and `deadline_alone_loses_recreation` exercise renewal, competing decisions and recreation from an empty store. |
| TTL-03 | `atomic_delete` covers success and rejection, including both hidden outcomes. `initial_consistent` and `trace_consistent` preserve synchronous indexes over arbitrary cleanup attempts. `unknown_needs_reconciliation` requires a new eligible read before another submission. | `lost_reply` tries blind replay and restart after both outcomes, then reconciles from the primary. |
| TTL-04 | `bounded` and `work_bound` bound physical keys and candidates. `first_pass` resets missing or stale cursors. `progresses` gives a nonempty page for a positive budget and nonempty suffix. | `late_insertion` witnesses a miss and a later visit with no shared snapshot. |

**Tested** — [The comparison](../scripts/check-ttl.sh) invokes
[the Lean model](../scripts/verify-ttl.lean) and
[the production collector](../sdks/go/direct/hitchstore/ttl.go).
It checks 5,760 deterministic traces covering six optional deadlines,
eight scan and eight validation samples, five intervening operations and
three submission outcomes. Each trace compares attempts, unknown commit,
visibility, the retained version, synchronous query rows and publication
on a single-key change feed with a Hitch double. It does not model
the transport. The Go test also exercises scope changes and pagination.

| Requirement | Implementation | Additional tests |
| --- | --- | --- |
| TTL-01 | `LoadInitializer`, `Operation.WithTTL`, `Store.Apply` | `TestLoadInitializerTTL`, `TestDocumentTTL`, the Node and Bun loopback fixtures and `TestLiveHitchTTL` |
| TTL-02 | `Store.reclaim` | `TestTTLFences` covers stale primary reads, manifest and key conflicts. `TestLiveTTLRecovery` races two actual submissions. |
| TTL-03 | `Store.plan`, `validateBatch` and `Store.commit` | `TestApplyChecksExpandedCountAndWireBudgetBeforeSubmitting` and `TestLiveTTLRecovery` cover limits, injected reply loss before or after a real commit and reopening. |
| TTL-04 | `Collector.Pass` and `Runtime.startTTL` | `TestTTLWalk`, `TestDocumentTTLLifetime` and two live Servers sharing one policy |

Run [the live checks](../scripts/check-hitch.sh) and repeat
`scripts/check-scale.sh` with `HITCH_FIXTURE_MODE=direct` and
`HITCH_FIXTURE_MODE=gateway`. Each uses three disposable Hitch Stores.
The fault injector wraps the public SDK and drops a successful decision
or returns an unknown result before dispatch. The tests reopen storage
with new cursors. The [CI gate](../.github/workflows/ci.yml) reruns both
routes and compares Lean to Go on the same checkout.

**Assumed** — A valid clock sample uses signed Unix microseconds and
does not lead the trusted time. Scope and policy are fenced at the
validation point. The existing Hitch revision, atomicity and marker
assumptions apply. The model takes revision agreement and encoded size
as inputs. Natural numbers abstract exact IDs and physical key order.
A read in the scheduling model supplies a fresh primary observation.
The page model denotes an exclusive seek over ordered keys.

**Unverified** — Production clock accuracy, every possible crash and
restore sequence, scheduler fairness, memory and I/O under load and
eventual collection are outside these checks. An expired Document may
remain visible indefinitely. The application must enforce access expiry.
