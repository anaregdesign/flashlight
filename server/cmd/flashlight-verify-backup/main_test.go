package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestVerifyBackupReadsOnlyArchiveSetting(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	dir := filepath.Join(root, "db")
	backup := filepath.Join(root, "backup")
	options := tarpstore.Options{}
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	store, err := options.OpenExistingWithObserver(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(store.Backup(ctx, backup), store.Close()); err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) (string, bool) {
		if name != "FLASHLIGHT_BACKUP_DIR" {
			t.Fatalf("verify read unexpected environment setting %q", name)
		}
		return backup, true
	}
	var output bytes.Buffer
	if err := run(ctx, lookup, &output); err != nil || output.String() != "verified backup at sequence 0 with 0 live keys\n" {
		t.Fatalf("verify: %q, %v", output.String(), err)
	}
}
