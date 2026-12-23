#!/usr/bin/env bash
# Run after lake build. A renamed or skipped test must not satisfy the check.
set -euo pipefail
cd "$(dirname "$0")/.."
python3 scripts/check-hosting.py
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
(
  cd formal
  lake env leanchecker ServiceOperations
  lake env lean -DwarningAsError=true --run ../scripts/verify-operations.lean health > "$out/health"
  lake env lean -DwarningAsError=true --run ../scripts/verify-operations.lean > "$out/families" || { cat "$out/families" >&2; exit 1; }
)
diff -u server/cmd/flashlight/testdata/prometheus.tsv "$out/families"
diff -u server/internal/health/testdata/health.tsv "$out/health"
check_contract() {
  go test -count=1 -v -run "^$2$" "./$1" | tee "$out/result"
  grep -q "^--- PASS: $2 " "$out/result"
}
check_contract server/cmd/flashlight TestMetricContract
check_contract server/internal/health TestProbeContract
check_contract sdks/go/direct TestDocumentAdmissionRejectsBeforeDecoding
check_contract sdks/go/direct TestWatchSaturationLeavesUnaryACKAvailableAndDrainCancels
check_contract sdks/go/direct TestSlowWatchWriterHasPerWriteDeadlineAndReleasesSlot
check_contract sdks/go/direct TestWatchFlushDeadline
check_contract sdks/go/direct/governor TestRefreshIsDemandDrivenCoalescedAndRechecked
check_contract sdks/go/direct/governor TestPendingAdmissionYieldsWorkerAndControl
check_contract sdks/go/direct/hitchstore TestStaticProjectionEmptyBackoffBoundsReads
check_contract sdks/go/direct/hitchstore TestStaticProjectionAdmissionYieldsControlToPeer
check_contract sdks/go/direct/hitchstore TestManagedProjectionAdmissionYieldsControlToPeer
check_contract sdks/go/direct/hitchstore TestProjectionSubdivisionYieldsControl
check_contract sdks/go/direct/hitchstore TestProjectionBatchesResumeAfterAdmission
check_contract sdks/go/direct/hitchstore TestHostedProjectionResumesBatchesBeforeACK
check_contract sdks/go/direct/hitchstore TestManagedProjectionRechecksFenceBeforeResuming
check_contract sdks/go/direct/internal/metrics TestApplyFeedback
(
  cd formal
  lake env leanchecker Hosting
  lake env lean -DwarningAsError=true --run ../scripts/verify-projection.lean > "$out/projection" || { cat "$out/projection" >&2; exit 1; }
  lake env lean -DwarningAsError=true --run ../scripts/verify-hosting.lean > "$out/hosting" || { cat "$out/hosting" >&2; exit 1; }
  lake env lean -DwarningAsError=true --run ../scripts/verify-batch-progress.lean | diff -u ../sdks/go/direct/hitchstore/testdata/projection_batches.tsv -
)
diff -u server/cmd/flashlight/testdata/hosting.tsv "$out/hosting"
check_contract server/cmd/flashlight TestHostingConfiguration
check_contract server/cmd/flashlight TestHostingTrust
check_contract server/cmd/flashlight TestHostingTrace
diff -u server/hosting/testdata/projection.tsv "$out/projection"
check_contract server/hosting TestProjectionValidation
check_contract server/hosting TestProjectionContract
check_contract server/hosting TestLoadWorkersSelectionAndWorkerOnlyPublisherGuard
check_contract server/hosting TestWorkersConfigKeyspaces
check_contract server/hosting TestOpenWorkersUsesServingPublisherWithoutWorkerOutput
check_contract server/hosting TestOpenWorkersRejectsServingSelectionMismatch
check_contract server/hosting TestProjectionCloseWaitsForFailure
check_contract server/hosting TestProjectionStartCloseRace
