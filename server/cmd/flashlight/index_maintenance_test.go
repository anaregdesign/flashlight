package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

func TestOfflineIndexCommands(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	var output bytes.Buffer
	lookup := testEnv(map[string]string{
		"FLASHLIGHT_DATA_DIR":         dir,
		"FLASHLIGHT_INDEX_COLLECTION": "orders",
		"FLASHLIGHT_INDEX_NAME":       "by_status_created",
		"FLASHLIGHT_INDEX_FIELDS":     `[{"path":["status"],"type":"string"},{"path":["created"],"type":"int64"}]`,
	})
	if err := run(ctx, withTestOperation("index-create", lookup), &output); err != nil {
		t.Fatal(err)
	}
	listEnv := withTestOperation("index-list", dbTestEnv(dir))
	if err := run(ctx, listEnv, &output); err != nil {
		t.Fatal(err)
	}
	var got []document.IndexDefinition
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || len(got) != 1 ||
		got[0].Collection != "orders" || got[0].Name != "by_status_created" || len(got[0].Fields) != 2 ||
		got[0].Fields[1].Type != document.Int64Field {
		t.Fatalf("index list = %s, error = %v", output.String(), err)
	}
	if err := run(ctx, withTestOperation("index-rebuild", lookup), &output); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, withTestOperation("index-drop", lookup), &output); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := run(ctx, listEnv, &output); err != nil || output.String() != "[]\n" {
		t.Fatalf("index list after drop = %q, error = %v", output.String(), err)
	}
}
