package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var scenarios = map[string]func(*worker, context.Context){
	"point-mixed":             (*worker).pointMixed,
	"indexed-query":           (*worker).indexedQuery,
	"indexed-query-projected": (*worker).indexedQuery,
	"indexed-export":          (*worker).indexedExport,
	"batch-enrichment":        (*worker).batchEnrichment,
	"hot-transaction":         (*worker).hotTransaction,
	"batch-ingest":            (*worker).batchIngest,
	"rolling-retention":       (*worker).rollingRetention,
	"collection-scan":         (*worker).collectionScan,
}

var (
	activityMask  = sdk.DocumentMask{"views", "metadata.last_seen"}
	orderMask     = sdk.DocumentMask{"updated_at", "status"}
	orderListMask = sdk.DocumentMask{"tenant", "updated_at", "status", "total_cents"}
	exportMask    = sdk.DocumentMask{"updated_at", "status", "total_cents", "customer.id", "metadata.channel"}
	enrichMask    = sdk.DocumentMask{"status", "total_cents", "customer.id"}
	stockMask     = sdk.DocumentMask{"stock"}
)

type worker struct {
	options
	client          *sdk.Client
	hotTransactions transactionRunner
	random          *rand.Rand
	payload         *rand.PCG
	scratch         []byte
	stats           map[string]*opStats
	ingestID        string
	ingested        uint64
	listCursor      string
	index           int
	retentionNext   *uint64
	retentionPrefix string
	stopped         bool
}

type transactionRunner interface {
	RunTransaction(context.Context, []sdk.Key, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error)) (*time.Time, error)
}

func measure(ctx context.Context, c options, client *sdk.Client, hotTransactions transactionRunner, retentionPositions []uint64, runID string, duration time.Duration) report {
	result := newReport(c, duration)
	workers := make([]worker, c.workers)
	start := make(chan struct{})
	var started, until time.Time
	operation := scenarios[c.scenario]
	var done sync.WaitGroup
	for i := range workers {
		w := &workers[i]
		*w = worker{
			options:         c,
			client:          client,
			hotTransactions: hotTransactions,
			random:          rand.New(rand.NewPCG(c.seed, uint64(i))),
			stats:           make(map[string]*opStats),
			index:           i,
		}
		if c.scenario == "batch-ingest" {
			w.payload = rand.NewPCG(c.seed, ^uint64(i))
			w.scratch = make([]byte, c.payloadBytes)
			w.ingestID = "event-" + runID + "-" + strconv.Itoa(i) + "-"
		}
		if c.scenario == "rolling-retention" {
			w.retentionNext = &retentionPositions[i]
			w.retentionPrefix = "retained-" + strconv.Itoa(i) + "-"
			w.scratch = make([]byte, c.payloadBytes)
		}
		done.Go(func() {
			<-start
			for !w.stopped && ctx.Err() == nil && time.Now().Before(until) {
				requestContext, cancel := context.WithTimeout(ctx, c.requestTimeout)
				operation(w, requestContext)
				cancel()
			}
		})
	}
	started = time.Now()
	until = started.Add(duration)
	close(start)
	done.Wait()
	finished := time.Now()
	result.StartedAt = started.UTC()
	result.FinishedAt = finished.UTC()
	result.ElapsedSeconds = finished.Sub(started).Seconds()
	result.aggregate(workers)
	return result
}

const missingReferencePrefix = "missing-"

func (w *worker) enrichmentKeys() []sdk.Key {
	keys := make([]sdk.Key, w.batchSize)
	number := w.random.IntN(w.documents)
	for i := range keys {
		if i > 0 && w.random.IntN(100) < w.batchDuplicate {
			keys[i] = keys[w.random.IntN(i)]
			continue
		}
		if w.random.IntN(100) < w.batchMissing {
			keys[i] = sdk.Key{Collection: sdk.Collection(w.collection), ID: sdk.ID(missingReferencePrefix + strconv.Itoa(number))}
		} else {
			keys[i] = w.documentKey(number)
		}
		number++
		if number == w.documents {
			number = 0
		}
	}
	return keys
}

func (w *worker) batchEnrichment(ctx context.Context) {
	keys := w.enrichmentKeys()
	var mask sdk.DocumentMask
	if w.batchProjected {
		mask = enrichMask
	}
	started := time.Now()
	results, err := w.client.BatchGet(ctx, keys, mask)
	found := 0
	for _, item := range results {
		gotDocument := item.Document != nil
		wantDocument := !strings.HasPrefix(string(item.Key.ID), missingReferencePrefix)
		if gotDocument != wantDocument {
			err = fmt.Errorf("enrichment reference %s found=%t, want %t", item.Key.ID, gotDocument, wantDocument)
			break
		}
		if gotDocument {
			found++
		}
	}
	w.record("batch_get_enrichment", started, found, 0, 0, err)
}

func (w *worker) record(name string, started time.Time, read, written, callbacks int, err error) {
	duration := time.Since(started)
	stats := w.stats[name]
	if stats == nil {
		stats = &opStats{}
		w.stats[name] = stats
	}
	stats.record(duration, read, written, callbacks, err)
}

func (w *worker) popularDocument() int {
	if w.random.IntN(100) < 80 {
		return w.random.IntN(max(1, w.documents/10))
	}
	return w.random.IntN(w.documents)
}

func (w *worker) pointMixed(ctx context.Context) {
	switch operation := w.random.IntN(100); {
	case operation < 80:
		key := w.documentKey(w.popularDocument())
		started := time.Now()
		_, err := w.client.Get(ctx, key)
		w.record("get", started, successCount(err, 1), 0, 0, err)
	case operation < 95:
		key := w.documentKey(w.popularDocument())
		body := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
			"views": integerValue(w.random.Int64N(100_000)),
			"metadata": mapValue(map[string]*flashlightv1.Value{
				"last_seen": timestampValue(fixtureEpoch + w.random.Int64N(86_400)),
			}),
		}}
		w.patch(ctx, "patch_activity", key, body, activityMask)
	default:
		keys := make([]sdk.Key, w.batchSize)
		for i := range keys {
			keys[i] = w.documentKey(w.popularDocument())
		}
		started := time.Now()
		results, err := w.client.BatchGet(ctx, keys)
		found := 0
		for _, item := range results {
			if item.Document != nil {
				found++
			}
		}
		w.record("batch_get", started, found, 0, 0, err)
	}
}

func (w *worker) patch(ctx context.Context, name string, key sdk.Key, body *flashlightv1.MapValue, mask sdk.DocumentMask) {
	started := time.Now()
	operation, err := sdk.TypedPatchOperation(key, body, mask, nil)
	if err == nil {
		_, err = w.client.Apply(ctx, operation)
	}
	w.record(name, started, 0, successCount(err, 1), 0, err)
}

func (w *worker) indexedQuery(ctx context.Context) {
	if w.random.IntN(100) < w.queryWritePercent {
		body := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
			"updated_at": timestampValue(fixtureEpoch + int64(w.documents) + w.random.Int64N(86_400)),
			"status":     stringValue(orderStatuses[w.random.IntN(len(orderStatuses))]),
		}}
		w.patch(ctx, "patch_indexed", w.documentKey(w.random.IntN(w.documents)), body, orderMask)
		return
	}
	query := sdk.Query{
		Collection: sdk.Collection(w.collection),
		Index:      queryIndex,
		EqualPrefix: []*flashlightv1.Scalar{
			{Value: &flashlightv1.Scalar_StringValue{StringValue: tenant(w.random.IntN(w.tenants()))}},
		},
		NextRange: &flashlightv1.Range{
			Lower: &flashlightv1.Scalar{Value: &flashlightv1.Scalar_TimestampValue{
				TimestampValue: &timestamppb.Timestamp{Seconds: fixtureEpoch + int64(w.random.IntN(max(1, w.documents/4)))},
			}},
		},
		PageSize: uint32(w.pageSize),
	}
	if w.scenario == "indexed-query-projected" {
		query.Mask = orderListMask
	}
	started := time.Now()
	first, err := w.client.Query(ctx, query)
	w.record("query_first_page", started, len(first.Documents), 0, 0, err)
	if err != nil || first.NextPageToken == "" {
		return
	}
	query.PageToken = first.NextPageToken
	started = time.Now()
	second, err := w.client.Query(ctx, query)
	w.record("query_next_page", started, len(second.Documents), 0, 0, err)
}

func (w *worker) exportQuery() (sdk.Query, int) {
	tenants := w.tenants()
	tenantNumber := w.random.IntN(tenants)
	tenantRows := (w.documents-1-tenantNumber)/tenants + 1
	rows := min(w.exportRange, tenantRows)
	first := w.random.IntN(tenantRows - rows + 1)
	lower := fixtureEpoch + int64(tenantNumber) + int64(first)*int64(tenants)
	upper := lower + int64(rows)*int64(tenants)
	query := sdk.Query{
		Collection: sdk.Collection(w.collection),
		Index:      queryIndex,
		EqualPrefix: []*flashlightv1.Scalar{
			{Value: &flashlightv1.Scalar_StringValue{StringValue: tenant(tenantNumber)}},
		},
		NextRange: &flashlightv1.Range{
			Lower: &flashlightv1.Scalar{Value: &flashlightv1.Scalar_TimestampValue{TimestampValue: &timestamppb.Timestamp{Seconds: lower}}},
			Upper: &flashlightv1.Scalar{Value: &flashlightv1.Scalar_TimestampValue{TimestampValue: &timestamppb.Timestamp{Seconds: upper}}},
		},
		PageSize: uint32(w.pageSize),
	}
	if w.exportProjected {
		query.Mask = exportMask
	}
	return query, rows
}

func (w *worker) indexedExport(ctx context.Context) {
	query, wantRows := w.exportQuery()
	rows := 0
	for {
		started := time.Now()
		page, err := w.client.Query(ctx, query)
		rows += len(page.Documents)
		if err == nil {
			if page.NextPageToken == "" && rows != wantRows {
				err = fmt.Errorf("export returned %d documents, want %d", rows, wantRows)
			}
			if page.NextPageToken != "" && (len(page.Documents) == 0 || page.NextPageToken == query.PageToken || rows >= wantRows) {
				err = fmt.Errorf("export returned a continuation without more results after %d of %d documents", rows, wantRows)
			}
		}
		w.record("query_export_page", started, len(page.Documents), 0, 0, err)
		if err != nil || page.NextPageToken == "" {
			return
		}
		query.PageToken = page.NextPageToken
	}
}

func (w *worker) hotTransaction(ctx context.Context) {
	pool := w.documents
	var transactions transactionRunner = w.client
	if w.random.IntN(100) < 90 {
		pool = min(w.hotKeys, w.documents)
		transactions = w.hotTransactions
	}
	first := w.random.IntN(pool)
	second := (first + 1) % pool
	keys := []sdk.Key{w.documentKey(first), w.documentKey(second)}
	callbacks := 0
	started := time.Now()
	_, err := transactions.RunTransaction(ctx, keys, func(_ context.Context, snapshot []sdk.BatchGetResult) ([]sdk.Operation, error) {
		callbacks++
		operations := make([]sdk.Operation, 0, len(snapshot))
		for i, row := range snapshot {
			if row.Document == nil {
				return nil, fmt.Errorf("inventory key %s is missing from fixture", row.Key.ID)
			}
			stock, ok := row.Document.Fields["stock"].GetKind().(*flashlightv1.Value_IntegerValue)
			if !ok {
				return nil, fmt.Errorf("inventory key %s has no integer stock", row.Key.ID)
			}
			// Transfer one unit between these inventory rows in the atomic batch.
			adjustment := int64(2*i - 1)
			body := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
				"stock": integerValue(stock.IntegerValue + adjustment),
			}}
			op, err := sdk.TypedPatchOperation(row.Key, body, stockMask, nil)
			if err != nil {
				return nil, err
			}
			operations = append(operations, op)
		}
		return operations, nil
	})
	w.record("transaction", started, len(keys)*callbacks, successCount(err, len(keys)), callbacks, err)
}

func (w *worker) batchIngest(ctx context.Context) {
	batch := make([]sdk.Operation, 0, w.batchSize)
	started := time.Now()
	for range w.batchSize {
		number := w.ingested
		w.ingested++
		key := sdk.Key{Collection: sdk.Collection(w.collection), ID: sdk.ID(w.ingestID + strconv.FormatUint(number, 10))}
		body := eventBody(number, w.random.IntN(32), makePayload(w.payload, w.scratch))
		batch = append(batch, sdk.TypedPutOperation(key, body, sdk.Exists(false)))
	}
	_, err := w.client.Apply(ctx, batch...)
	w.record("apply_insert_batch", started, 0, successCount(err, len(batch)), 0, err)
}

func (w *worker) retainedKey(sequence uint64) sdk.Key {
	return sdk.Key{Collection: sdk.Collection(w.collection), ID: sdk.ID(w.retentionPrefix + strconv.FormatUint(sequence, 10))}
}

func (w *worker) rollingRetention(ctx context.Context) {
	started := time.Now()
	next := *w.retentionNext
	owned := uint64((w.documents-1-w.index)/w.workers + 1)
	var expired sdk.Key
	if next < owned {
		expired = w.documentKey(w.index + int(next)*w.workers)
	} else {
		expired = w.retainedKey(next - owned)
	}
	payload := makePayload(rand.NewPCG(w.seed+next, ^uint64(w.index)), w.scratch)
	body := eventBody(next, w.random.IntN(32), payload)
	_, err := w.client.Apply(ctx,
		sdk.TypedPutOperation(w.retainedKey(next), body, sdk.Exists(false)),
		sdk.DeleteOperation(expired, sdk.Exists(true)),
	)
	if err == nil {
		*w.retentionNext = next + 1
	} else {
		// The outcome of a failed RPC can be unknown. Stop this worker rather
		// than treating a guessed cursor as a valid steady-state workload.
		w.stopped = true
	}
	w.record("apply_replace", started, 0, successCount(err, 1), 0, err)
}

func (w *worker) collectionScan(ctx context.Context) {
	started := time.Now()
	page, err := w.client.List(ctx, sdk.Collection(w.collection), uint32(w.pageSize), w.listCursor)
	if err == nil {
		w.listCursor = page.NextPageToken
	}
	w.record("list_page", started, len(page.Documents), 0, 0, err)
}

func successCount(err error, count int) int {
	if err != nil {
		return 0
	}
	return count
}
