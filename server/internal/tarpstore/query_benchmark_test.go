package tarpstore

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/documenttest"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/tarp"
)

func BenchmarkSelectiveCompoundQuery(b *testing.B) {
	const count = 100_000
	ctx := b.Context()
	dir := filepath.Join(b.TempDir(), "db")
	db, err := tarp.OpenContext(ctx, dir, Options{}.tarpOptions())
	if err != nil {
		b.Fatal(err)
	}
	var batch tarp.WriteBatch
	const updateTime = document.UpdateTime(1)
	batch.Put(updateTimeKey, encodeUpdateTime(updateTime))
	for i := range count {
		key := fixtureKey(fmt.Sprintf("order-%06d", i))
		body := fmt.Sprintf(`{"status":"state-%d","created":%d,"customer":"customer","amount_cents":4750}`, i%10, i)
		record, err := encode(key, updateTime, updateTime, documenttest.Object(body))
		if err != nil {
			b.Fatal(err)
		}
		batch.Put(storageKey(key), record)
		if batch.Len() == indexBatchSize {
			if err := db.Apply(&batch); err != nil {
				b.Fatal(err)
			}
			batch.Reset()
		}
	}
	if err := db.Apply(&batch); err != nil {
		b.Fatal(err)
	}
	telemetry := metrics.New()
	store, err := newStore(ctx, db, dir, telemetry)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { closeIndexedTestStore(b, store) })
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		b.Fatal(err)
	}
	service := document.NewService(store)
	query := queryStatus("state-5")
	query.NextRange = &document.QueryRange{
		Lower: &document.Scalar{Type: document.Int64Field, Int64: 50000},
		Upper: &document.Scalar{Type: document.Int64Field, Int64: 50100},
	}
	page := mustQuery(b, service, query)
	if page.NextToken != "" || len(page.Documents) != 10 || page.Documents[0].GetKey().GetId() != "order-050005" {
		b.Fatalf("unexpected Query: %+v", page)
	}
	scrape := httptest.NewRecorder()
	telemetry.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, sample := range []string{"flashlight_query_index_entries_examined_total 10\n", "flashlight_query_documents_read_total 10\n"} {
		if !strings.Contains(scrape.Body.String(), sample) {
			b.Fatalf("missing metric %q", sample)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		mustQuery(b, service, query)
	}
	b.ReportMetric(count, "fixture-docs")
	b.ReportMetric(10, "keys/op")
	b.ReportMetric(10, "docs/op")
}

func BenchmarkIndexedApply(b *testing.B) {
	const batchSize = 16
	for _, test := range []struct {
		name    string
		indexed bool
	}{
		{name: "no-index"},
		{name: "compound-index", indexed: true},
	} {
		b.Run(test.name, func(b *testing.B) {
			ctx := b.Context()
			dir := filepath.Join(b.TempDir(), "db")
			store := openIndexedTestStore(b, ctx, dir)
			if test.indexed {
				if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
					b.Fatal(err)
				}
			}
			service := document.NewService(store)
			padding := strings.Repeat("a", 448)
			bodies := [2]*flashlightv1.MapValue{
				documenttest.Object(fmt.Sprintf(`{"status":"pending","created":50000,"note":%q}`, padding)),
				documenttest.Object(fmt.Sprintf(`{"status":"done","created":4975,"note":%q}`, padding)),
			}
			ops := make([]document.Operation, batchSize)
			for i := range ops {
				ops[i] = document.Operation{Key: fixtureKey(fmt.Sprintf("op-%03d", i)), Kind: document.Put, Precondition: missingDocumentCondition(), Body: bodies[0]}
			}
			updateTimes := mustApply(b, service, ops...)
			for i := range ops {
				ops[i].Precondition = matchingUpdateTime(updateTimes[i])
			}
			which := 1
			b.ReportAllocs()
			for b.Loop() {
				for i := range ops {
					ops[i].Precondition.UpdateTime = updateTimes[i]
					ops[i].Body = bodies[which]
				}
				updateTimes = mustApply(b, service, ops...)
				which = 1 - which
			}
			b.ReportMetric(batchSize, "documents/batch")
		})
	}
}
