package tarpstore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anaregdesign/tarp"
)

func TestInitializeCanceledWithoutCreatingDirectory(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := filepath.Join(t.TempDir(), "db")
	if err := (Options{}).Initialize(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("Initialize returned %v, want context.Canceled", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("database directory stat returned %v, want not exist", err)
	}
}

func TestOpenUsesConfiguredValueCacheBudget(t *testing.T) {
	const budget = 3 << 20
	options := Options{ValueCacheBudgetBytes: budget}
	dir := filepath.Join(t.TempDir(), "db")
	if err := options.Initialize(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	store, err := options.OpenExistingWithObserver(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	if got := store.Stats().ValueCache.LimitBytes; got != budget {
		t.Fatalf("value cache budget = %d bytes, want %d", got, budget)
	}
}

func TestDestinationErrorReportsOnlyTheCurrentPublicationOutcome(t *testing.T) {
	prior := &tarp.OpError{Operation: "repair DATA", Outcome: tarp.Unknown, Err: fs.ErrPermission}
	unhealthy := errors.Join(tarp.ErrUnhealthy, prior)
	if got := destinationError(unhealthy); got != unhealthy {
		t.Fatalf("prior source failure changed into a destination failure: %v", got)
	}
	failed := &tarp.OpError{Operation: "backup", Outcome: tarp.NotApplied, Err: prior}
	if got := destinationError(failed); got != failed {
		t.Fatalf("not-applied backup changed into a destination failure: %v", got)
	}
	uncertain := &tarp.OpError{Operation: "restore", Outcome: tarp.Unknown, Err: fs.ErrPermission}
	if got := destinationError(uncertain); !errors.Is(got, uncertain) || !strings.Contains(got.Error(), "inspect the destination") {
		t.Fatalf("uncertain restore missing destination guidance: %v", got)
	}
}
