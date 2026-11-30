package document

import (
	"errors"
	"strings"
	"testing"
)

func TestPageCountDoesNotRequireTransportBudget(t *testing.T) {
	page, err := newPage(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{Body: []byte("{}" + strings.Repeat(" ", MaxBodyBytes-2))}
	for i := range DefaultPageSize {
		if kept, err := page.Add(doc); !kept || err != nil {
			t.Fatalf("Add document %d = %t, %v", i, kept, err)
		}
	}
	if kept, err := page.Add(doc); kept || err != nil || !page.Full() {
		t.Fatalf("Add beyond page count = %t, %v; full = %t", kept, err, page.Full())
	}
}

func TestPageBudgetPreservesLastAcceptedDocument(t *testing.T) {
	page, err := newPage(5, func(total int) bool { return total <= 4 })
	if err != nil {
		t.Fatal(err)
	}
	fit := Document{Key: Key{ID: "fit"}, Body: []byte("{}  ")}
	oversize := Document{Key: Key{ID: "overflow"}, Body: []byte("{}   ")}
	if kept, err := page.Add(oversize); kept || !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("Add over-budget first document = %t, %v", kept, err)
	}
	if kept, err := page.Add(fit); !kept || err != nil {
		t.Fatalf("Add exact budget = %t, %v", kept, err)
	}
	if kept, err := page.Add(Document{Body: []byte("{}")}); kept || err != nil {
		t.Fatalf("Add continuation after byte cut = %t, %v", kept, err)
	}
	if len(page.Documents) != 1 || page.Documents[0].Key.ID != "fit" {
		t.Fatalf("page contains %v", page.Documents)
	}
}
