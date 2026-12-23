package config

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var workerSelectionOracle = flag.String("worker-selection-oracle", "", "Lean workload selection cases")

func TestWorkerSelectionOracle(t *testing.T) {
	if *workerSelectionOracle == "" {
		t.Skip("Lean worker selection oracle not supplied")
	}
	data, err := os.ReadFile(*workerSelectionOracle)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"missing": "projection", "ttl": "ttl", "projection": "projection",
		"ttl,projection": "both", "projection,ttl": "both",
		"empty": "reject", "trailing-empty": "reject", "leading-empty": "reject",
		"duplicate-ttl": "reject", "duplicate-projection": "reject",
		"unknown": "reject", "wrong-case": "reject", "whitespace": "reject",
	}
	seen := make(map[string]bool, len(cases))
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) != 2 || seen[cols[0]] || cases[cols[0]] != cols[1] {
			t.Fatalf("unexpected Lean worker selection case %q", line)
		}
		seen[cols[0]] = true
		if cols[0] == "missing" {
			got, err := LoadWorkerProduct(lookup(namespaceEnv()))
			if err != nil || got.Workloads != (Workloads{Projection: true}) {
				t.Fatalf("omitted workloads = %+v, %v", got.Workloads, err)
			}
			continue
		}
		raw := cols[0]
		switch cols[0] {
		case "empty":
			raw = ""
		case "trailing-empty":
			raw = "ttl,"
		case "leading-empty":
			raw = ",ttl"
		case "duplicate-ttl":
			raw = "ttl,ttl"
		case "duplicate-projection":
			raw = "projection,projection"
		case "wrong-case":
			raw = "TTL"
		case "whitespace":
			raw = " ttl"
		}
		got, err := parseWorkloads(raw)
		if cols[1] == "reject" {
			if err == nil {
				t.Errorf("accepted %q", raw)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", raw, err)
			continue
		}
		want := map[string]Workloads{
			"ttl": {TTL: true}, "projection": {Projection: true},
			"both": {TTL: true, Projection: true},
		}[cols[1]]
		if got != want {
			t.Errorf("%q = %+v, want %+v", raw, got, want)
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("checked %d of %d Lean worker selection cases", len(seen), len(cases))
	}
}
