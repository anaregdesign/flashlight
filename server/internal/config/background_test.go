package config

import (
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
)

func TestLoadBackgroundMetricsAddress(t *testing.T) {
	const name = "FLASHLIGHT_METRICS_LISTEN_ADDR"
	if addr, err := LoadMetrics(lookup(nil)); err != nil || addr.Address != "" {
		t.Fatalf("metrics enabled by default: %v, %v", addr, err)
	}
	for input, want := range map[string]string{
		"127.0.0.1:9001":          "127.0.0.1:9001",
		"[0:0:0:0:0:0:0:1]:65535": "[::1]:65535",
	} {
		values := namespaceEnv()
		values[name] = input
		if addr, err := LoadMetrics(lookup(values)); err != nil || addr.Address != want {
			t.Errorf("address %q gave %v, %v", input, addr, err)
		}
	}
	for _, key := range []string{tlsCertFile.name, tlsKeyFile.name, tlsClientCAFile.name} {
		values := namespaceEnv()
		delete(values, key)
		values[name] = "127.0.0.1:9001"
		if _, err := LoadMetrics(lookup(values)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("missing %s: %v", key, err)
		}
	}
	for _, input := range []string{
		"", ":9090", "localhost:9090", "0.0.0.0:9090", "[::]:9090", "192.0.2.1:9090",
		"[::ffff:192.0.2.1]:9090", "[::1%lo0]:9090", "127.0.0.1", "127.0.0.1:0",
		"127.0.0.1:65536", "127.0.0.1:http", "https://127.0.0.1:9090",
	} {
		if _, err := LoadMetrics(lookup(map[string]string{name: input})); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("address %q gave %v", input, err)
		}
	}
}

func TestLoadGovernor(t *testing.T) {
	const (
		concurrency = "FLASHLIGHT_PROJECTION_CONCURRENCY"
		keys        = "FLASHLIGHT_PROJECTION_BATCH_KEYS"
		work        = "FLASHLIGHT_PROJECTION_WORK_MIB"
		interval    = "FLASHLIGHT_PROJECTION_MIN_INTERVAL"
		signal      = "FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE"
		budget      = "FLASHLIGHT_PROJECTION_APPLY_BUDGET"
	)
	if got, err := LoadGovernor(lookup(nil)); err != nil || got.Concurrency != 4 || got.BatchKeys != 16 || got.WorkMiB != 80 ||
		got.ApplyLatencyFile != "" || got.ApplyLatencySource != nil || got.ApplyBudget != 0 {
		t.Fatalf("unexpected projection defaults %+v, %v", got, err)
	}
	values := map[string]string{
		concurrency: "3", keys: "8", work: "24", interval: "250us",
		signal: "/run/flashlight/apply.json", budget: "20ms",
	}
	want := governor.Config{Concurrency: 3, BatchKeys: 8, WorkMiB: 24, MinInterval: 250 * time.Microsecond,
		ApplyLatencyFile: values[signal], ApplyBudget: 20 * time.Millisecond}
	if got, err := LoadGovernor(lookup(values)); err != nil || got.Concurrency != want.Concurrency ||
		got.BatchKeys != want.BatchKeys || got.WorkMiB != want.WorkMiB || got.MinInterval != want.MinInterval ||
		got.ApplyLatencyFile != want.ApplyLatencyFile || got.ApplyBudget != want.ApplyBudget || got.ApplyLatencySource != nil {
		t.Fatalf("projection settings %+v, %v", got, err)
	}
	for _, invalid := range []map[string]string{
		{concurrency: "0"}, {concurrency: "5"}, {keys: "17"}, {work: "81"}, {keys: "8", work: "11"},
		{interval: "-1ms"}, {interval: "1001ms"}, {interval: "1"}, {signal: values[signal]}, {budget: "20ms"},
		{signal: "relative", budget: "20ms"}, {signal: values[signal], budget: "1500ns"},
	} {
		if _, err := LoadGovernor(lookup(invalid)); err == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}

func TestLoadRepair(t *testing.T) {
	const (
		id      = "FLASHLIGHT_REBUILD_RUN_ID"
		file    = "FLASHLIGHT_REBUILD_CHECKPOINT_FILE"
		restart = "FLASHLIGHT_REBUILD_RESUME"
		path    = "/state/checkpoint"
	)
	if got, err := LoadRepair(lookup(nil)); err != nil || got != (Repair{}) {
		t.Fatalf("unexpected repair defaults %+v, %v", got, err)
	}
	for _, setting := range []string{"", "true", "false"} {
		values := map[string]string{id: "orders-01", file: path}
		if setting != "" {
			values[restart] = setting
		}
		want := Repair{RunID: values[id], CheckpointFile: path, Resume: setting == "true"}
		if got, err := LoadRepair(lookup(values)); err != nil || got != want {
			t.Errorf("repair settings %+v gave %+v, %v", values, got, err)
		}
	}
	for _, invalid := range []map[string]string{
		{id: "orders-01"}, {file: path}, {restart: "true"}, {file: path, restart: "true"},
		{id: "invalid run", file: path}, {id: strings.Repeat("a", 65), file: path},
		{id: "orders-01", file: "relative"}, {id: "orders-01", file: path, restart: "1"},
		{id: "orders-01", file: path, restart: "TRUE"},
	} {
		if _, err := LoadRepair(lookup(invalid)); err == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}

func TestLoadServerApplyOutput(t *testing.T) {
	const name = "FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE"
	env := namespaceEnv()
	env[name] = "/run/flashlight/apply.json"
	if s, err := LoadServer(lookup(env)); err != nil || s.ApplyLatencyOutput != env[name] {
		t.Fatalf("unexpected output path %q, %v", s.ApplyLatencyOutput, err)
	}
	for _, invalid := range []string{"", "sample.json", "/", "/run/../tmp/sample", "/run/flashlight/"} {
		env[name] = invalid
		if _, err := LoadServer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("sample path %q gave %v", invalid, err)
		}
	}
}
