package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestRestoreRejectsCorruptBackupWithoutPublishingDestination(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(backup, "BACKUP"), []byte("corrupt backup metadata"), 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "restored")
	values := map[string]string{"FLASHLIGHT_DATA_DIR": destination, "FLASHLIGHT_BACKUP_DIR": backup}
	lookup := func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
	if err := run(ctx, lookup); err == nil {
		t.Fatal("corrupt backup restored")
	}
	if _, err := os.Stat(destination); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("restore published the corrupt destination: %v", err)
	}
}
