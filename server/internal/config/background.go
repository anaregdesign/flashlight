package config

import (
	"errors"
	"net/netip"
	"path/filepath"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/governor"
)

func localMetrics(raw string) (string, error) {
	a, err := netip.ParseAddrPort(raw)
	if err != nil || !a.Addr().IsLoopback() || a.Addr().Zone() != "" || a.Port() == 0 {
		return "", errors.New("expected numeric loopback IP and nonzero port")
	}
	return a.String(), nil
}

func absoluteFile(raw string) (string, error) {
	if !filepath.IsAbs(raw) || filepath.Clean(raw) != raw || filepath.Dir(raw) == raw {
		return "", errors.New("expected a clean absolute file path")
	}
	return raw, nil
}

func parseResume(raw string) (bool, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("expected true or false")
	}
}

var (
	backgroundAddr = variable[string]{name: "FLASHLIGHT_BACKGROUND_METRICS_ADDR", meaning: "private process metrics listener", parse: localMetrics}
	outputFile     = variable[string]{name: "FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE", meaning: "Server p95 sample destination", parse: absoluteFile}
	parallel       = variable[int]{name: "FLASHLIGHT_PROJECTION_CONCURRENCY", meaning: "concurrent reconciliation attempts", parse: count(4), fallback: governor.DefaultConfig().Concurrency}
	batchKeys      = variable[int]{name: "FLASHLIGHT_PROJECTION_BATCH_KEYS", meaning: "distinct keys per reconciliation batch", parse: count(16), fallback: governor.DefaultConfig().BatchKeys}
	workMiB        = variable[int]{name: "FLASHLIGHT_PROJECTION_WORK_MIB", meaning: "encoded work budget in MiB", parse: count(80), fallback: governor.DefaultConfig().WorkMiB}
	minInterval    = variable[time.Duration]{name: "FLASHLIGHT_PROJECTION_MIN_INTERVAL", meaning: "minimum spacing between attempts", parse: time.ParseDuration}
	sampleFile     = variable[string]{name: "FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE", meaning: "foreground p95 sample source", parse: absoluteFile}
	applyBudget    = variable[time.Duration]{name: "FLASHLIGHT_PROJECTION_APPLY_BUDGET", meaning: "foreground p95 threshold", parse: duration}
	runID          = variable[string]{name: "FLASHLIGHT_REBUILD_RUN_ID", meaning: "unique quiescent repair window", parse: nonempty}
	checkpoint     = variable[string]{name: "FLASHLIGHT_REBUILD_CHECKPOINT_FILE", meaning: "private progress file", parse: absoluteFile}
	resume         = variable[bool]{name: "FLASHLIGHT_REBUILD_RESUME", meaning: "resume a quiescent repair", parse: parseResume}
)

func LoadMetrics(lookup Lookup) (string, error) {
	env := environment{lookup: lookup}
	addr := read(&env, backgroundAddr)
	return addr, env.err
}

func LoadGovernor(lookup Lookup) (governor.Config, error) {
	env := environment{lookup: lookup}
	c := governor.Config{
		Concurrency:      read(&env, parallel),
		BatchKeys:        read(&env, batchKeys),
		WorkMiB:          read(&env, workMiB),
		MinInterval:      read(&env, minInterval),
		ApplyLatencyFile: read(&env, sampleFile),
		ApplyBudget:      read(&env, applyBudget),
	}
	if env.err != nil {
		return c, env.err
	}
	return c, c.Validate()
}

type Repair struct {
	RunID, CheckpointFile string
	Resume                bool
}

func LoadRepair(lookup Lookup) (Repair, error) {
	env := environment{lookup: lookup}
	c := Repair{RunID: read(&env, runID), CheckpointFile: read(&env, checkpoint), Resume: read(&env, resume)}
	if env.err != nil {
		return c, env.err
	}
	if c.CheckpointFile == "" && (c.RunID != "" || c.Resume) || c.CheckpointFile != "" && !document.ValidMessagingName(c.RunID) {
		return c, errors.New("checkpointing and resume require both FLASHLIGHT_REBUILD_CHECKPOINT_FILE and a valid FLASHLIGHT_REBUILD_RUN_ID")
	}
	return c, nil
}
