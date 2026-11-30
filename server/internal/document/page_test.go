package document

import (
	"errors"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
)

func TestPageCountDoesNotRequireTransportBudget(t *testing.T) {
	page, err := newPage(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := &Document{}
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
	page, err := newPage(5, &PageBudget{Limit: 3, Size: func(doc *Document) (int, error) {
		return len(doc.GetKey().GetId()), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	fit := &Document{Key: &flashlightv1.DocumentKey{Id: "fit"}}
	oversize := &Document{Key: &flashlightv1.DocumentKey{Id: "overflow"}}
	if kept, err := page.Add(oversize); kept || !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("Add over-budget first document = %t, %v", kept, err)
	}
	if kept, err := page.Add(fit); !kept || err != nil {
		t.Fatalf("Add exact budget = %t, %v", kept, err)
	}
	if kept, err := page.Add(&Document{Key: &flashlightv1.DocumentKey{Id: "next"}}); kept || err != nil {
		t.Fatalf("Add continuation after byte cut = %t, %v", kept, err)
	}
	if len(page.Documents) != 1 || page.Documents[0].GetKey().GetId() != "fit" {
		t.Fatalf("page contains %v", page.Documents)
	}
}
