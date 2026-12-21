package config

import (
	"os"
	"strings"
	"testing"
)

func TestNamespaceOracle(t *testing.T) {
	data, err := os.ReadFile("testdata/namespace.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 81 {
		t.Fatalf("oracle cases %d", len(lines))
	}
	for _, line := range lines {
		name, want, ok := strings.Cut(line, "\t")
		got, err := keyspaceName(name)
		if !ok || (want == "-") != (err != nil) || err == nil && got != want {
			t.Fatalf("Namespace %q got %q %v want %q", name, got, err, want)
		}
	}
}
