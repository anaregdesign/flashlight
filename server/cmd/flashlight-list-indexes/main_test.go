package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
	"github.com/anaregdesign/tarp"
)

func TestOfflineIndexList(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	lookup := func(name string) (string, bool) { return dir, name == "FLASHLIGHT_DATA_DIR" }
	options := tarpstore.Options{}
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(ctx, lookup, &output); err != nil || output.String() != "[]\n" {
		t.Fatalf("empty catalog: %q, %v", output.String(), err)
	}
	store, err := options.OpenExistingWithObserver(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := document.IndexDefinition{
		Collection: "orders", Name: "by_status_created",
		Fields: []document.IndexField{
			{Path: []string{"status"}, Type: document.StringField},
			{Path: []string{"created"}, Type: document.Int64Field},
		},
	}
	defer func() {
		if store != nil {
			_ = store.Close()
		}
	}()
	if err := store.CreateIndex(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, lookup, io.Discard); !errors.Is(err, tarp.ErrLocked) {
		t.Fatalf("catalog listing with a live handle = %v, want ErrLocked", err)
	}
	err = store.Close()
	store = nil
	if err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := run(ctx, lookup, &output); err != nil {
		t.Fatal(err)
	}
	var got []document.IndexDefinition
	if err := json.Unmarshal(output.Bytes(), &got); err != nil || !reflect.DeepEqual(got, []document.IndexDefinition{want}) {
		t.Fatalf("catalog: %q, %v", output.String(), err)
	}
}
