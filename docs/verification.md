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
| MET-01 to MET-04 and OPS-01 to OPS-02 | [ServiceOperations](../formal/ServiceOperations.lean) models the vocabulary and probe outcomes. | [Scrape and probe checks](../scripts/check-operations.sh) |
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
