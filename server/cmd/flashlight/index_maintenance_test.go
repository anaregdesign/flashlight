package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestOfflineIndexCommands(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store, err := tarpstore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	flags := []string{"-data", dir, "-collection", "orders", "-name", "by_status_created"}
	create := append([]string{"create"}, flags...)
	create = append(create, "-fields", `[{"path":["status"],"type":"string"},{"path":["created"],"type":"int64"}]`)
	if err := runIndexMaintenance(ctx, create, &output); err != nil {
		t.Fatal(err)
	}
	if err := runIndexMaintenance(ctx, []string{"list", "-data", dir}, &output); err != nil {
		t.Fatal(err)
	}
	var got []document.IndexDefinition
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || len(got) != 1 ||
		got[0].Collection != "orders" || got[0].Name != "by_status_created" || len(got[0].Fields) != 2 ||
		got[0].Fields[1].Type != document.Int64Field {
		t.Fatalf("index list = %s, error = %v", output.String(), err)
	}
	if err := runIndexMaintenance(ctx, append([]string{"rebuild"}, flags...), &output); err != nil {
		t.Fatal(err)
	}
	if err := runIndexMaintenance(ctx, append([]string{"drop"}, flags...), &output); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := runIndexMaintenance(ctx, []string{"list", "-data", dir}, &output); err != nil || output.String() != "[]\n" {
		t.Fatalf("index list after drop = %q, error = %v", output.String(), err)
	}
}
