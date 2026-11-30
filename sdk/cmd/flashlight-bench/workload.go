package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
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
	"hot-transaction":         (*worker).hotTransaction,
	"batch-ingest":            (*worker).batchIngest,
	"collection-scan":         (*worker).collectionScan,
}

var (
	activityMask  = sdk.DocumentMask{"views", "metadata.last_seen"}
	orderMask     = sdk.DocumentMask{"updated_at", "status"}
	orderListMask = sdk.DocumentMask{"tenant", "updated_at", "status", "total_cents"}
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
}

type transactionRunner interface {
	RunTransaction(context.Context, []sdk.Key, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error)) (*time.Time, error)
}

func measure(ctx context.Context, c options, client *sdk.Client, hotTransactions transactionRunner, runID string, duration time.Duration) report {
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
		}
		if c.scenario == "batch-ingest" {
			w.payload = rand.NewPCG(c.seed, ^uint64(i))
			w.scratch = make([]byte, c.payloadBytes)
			w.ingestID = "event-" + runID + "-" + strconv.Itoa(i) + "-"
		}
		done.Go(func() {
			<-start
			for ctx.Err() == nil && time.Now().Before(until) {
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
		body := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
			"kind":        stringValue(eventTypes[number%uint64(len(eventTypes))]),
			"tenant":      stringValue(tenant(w.random.IntN(32))),
			"received_at": timestampValue(fixtureEpoch + int64(number%2_000_000_000)),
			"session":     stringValue(strconv.FormatUint(number/4, 36)),
			"payload":     stringValue(makePayload(w.payload, w.scratch)),
		}}
		batch = append(batch, sdk.TypedPutOperation(key, body, sdk.Exists(false)))
	}
	_, err := w.client.Apply(ctx, batch...)
	w.record("apply_insert_batch", started, 0, successCount(err, len(batch)), 0, err)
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
