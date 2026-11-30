package tarpstore_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	formatCollection = "orders"
	formatSeedCount  = 64
	formatBatchSize  = 16
	formatQuerySize  = 8
	formatExactTotal = int64(9_007_199_254_740_993)
)

var formatIndex = document.IndexDefinition{
	Collection: formatCollection,
	Name:       "by_country_total",
	Fields: []document.IndexField{
		{Path: []string{"routing", "customer", "country"}, Type: document.StringField},
		{Path: []string{"billing", "total"}, Type: document.Int64Field},
	},
}

var formatSizes = []struct {
	name  string
	lines int
}{
	{name: "small", lines: 8},
	{name: "large", lines: 96},
}

type formatBody struct {
	payload *flashlightv1.MapValue
	size    int
}

type formatFixture struct {
	key    *flashlightv1.DocumentKey
	bodies [2]formatBody
}

func makeFormatFixtures(tb testing.TB, count, lines int) []formatFixture {
	tb.Helper()
	fixtures := make([]formatFixture, count)
	for i := range fixtures {
		fixture := &fixtures[i]
		fixture.key = &flashlightv1.DocumentKey{Collection: formatCollection, Id: fmt.Sprintf("order-%04d", i)}
		for version := range fixture.bodies {
			raw, err := json.Marshal(formatFixtureObject(i, version, lines))
			if err != nil {
				tb.Fatal(err)
			}
			payload, err := flashlightv1.ParseJSONObject(raw)
			if err != nil {
				tb.Fatal(err)
			}
			fixture.bodies[version] = formatBody{payload: payload, size: proto.Size(payload)}
		}
	}
	return fixtures
}

func formatFixtureObject(order, version, count int) map[string]any {
	lines := make([]any, count)
	for i := range lines {
		lines[i] = map[string]any{
			"product": map[string]any{
				"sku":  fmt.Sprintf("sku-%03d", i),
				"name": fmt.Sprintf("Product %d for order %d / 京都", i, order),
			},
			"quantity": int64(i%8 + 1),
			"price":    json.Number("12.34567890123456789"),
			"notes":    []any{"packed", strings.Repeat("note ", 12), nil, i%2 == 0, int64(-3)},
		}
	}
	return map[string]any{
		"billing": map[string]any{
			"adjustments": []any{int64(0), json.Number("0.01"), nil},
			"total":       formatExactTotal + int64(order*2+version),
		},
		"lines": lines,
		"routing": map[string]any{
			"customer": map[string]any{
				"country": [2]string{"JP", "US"}[version],
				"label":   "client \"A\"",
			},
			"region": "east",
		},
		"tags": []any{"ready", map[string]any{"flag": true}, []any{int64(22), "ok"}},
	}
}

func openFormatStore(tb testing.TB, dir string, initialize bool) *tarpstore.Store {
	tb.Helper()
	options := tarpstore.Options{}
	if initialize {
		if err := options.Initialize(tb.Context(), dir); err != nil {
			tb.Fatal(err)
		}
	}
	store, err := options.OpenExistingWithObserver(tb.Context(), dir, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return store
}

func startFormatClient(store *tarpstore.Store) (flashlightv1connect.DocumentServiceClient, func()) {
	path, handler := connectapi.NewHandler(document.NewService(store))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	client := server.Client()
	transport := client.Transport.(*http.Transport)
	transport.DisableCompression = true
	return flashlightv1connect.NewDocumentServiceClient(client, server.URL,
		connect.WithAcceptCompression("gzip", nil, nil)), server.Close
}

func formatUpdatePrecondition(value *timestamppb.Timestamp) *flashlightv1.Precondition {
	return &flashlightv1.Precondition{ConditionType: &flashlightv1.Precondition_UpdateTime{UpdateTime: value}}
}

func prepareFormatApply(fixtures []formatFixture, version int, replace bool) (*flashlightv1.ApplyRequest, []*flashlightv1.Precondition_UpdateTime) {
	request := &flashlightv1.ApplyRequest{Operations: make([]*flashlightv1.Operation, len(fixtures))}
	var conditions []*flashlightv1.Precondition_UpdateTime
	if replace {
		conditions = make([]*flashlightv1.Precondition_UpdateTime, len(fixtures))
	}
	for i, fixture := range fixtures {
		put := &flashlightv1.Put{Body: fixture.bodies[version].payload}
		if replace {
			condition := &flashlightv1.Precondition_UpdateTime{}
			conditions[i] = condition
			put.CurrentDocument = &flashlightv1.Precondition{ConditionType: condition}
		} else {
			put.CurrentDocument = &flashlightv1.Precondition{ConditionType: &flashlightv1.Precondition_Exists{Exists: false}}
		}
		request.Operations[i] = &flashlightv1.Operation{Key: fixture.key, Change: &flashlightv1.Operation_Put{Put: put}}
	}
	return request, conditions
}

func applyFormatRequest(tb testing.TB, client flashlightv1connect.DocumentServiceClient, request *flashlightv1.ApplyRequest) []*timestamppb.Timestamp {
	tb.Helper()
	response, err := client.Apply(tb.Context(), connect.NewRequest(request))
	if err != nil {
		tb.Fatal(err)
	}
	return response.Msg.GetUpdateTimes()
}

func seedFormatFixtures(tb testing.TB, client flashlightv1connect.DocumentServiceClient, fixtures []formatFixture) []*timestamppb.Timestamp {
	tb.Helper()
	times := make([]*timestamppb.Timestamp, 0, len(fixtures))
	for i := 0; i < len(fixtures); i += formatBatchSize {
		request, _ := prepareFormatApply(fixtures[i:min(i+formatBatchSize, len(fixtures))], 0, false)
		times = append(times, applyFormatRequest(tb, client, request)...)
	}
	if len(times) != len(fixtures) {
		tb.Fatalf("seed returned %d update times, want %d", len(times), len(fixtures))
	}
	return times
}

func assertFormatDocument(tb testing.TB, got *flashlightv1.Document, fixture formatFixture, version int, updateTime *timestamppb.Timestamp) {
	tb.Helper()
	if !proto.Equal(got.GetKey(), fixture.key) || !proto.Equal(got.GetUpdateTime(), updateTime) {
		tb.Fatalf("unexpected key or update time: %v %v", got.GetKey(), got.GetUpdateTime())
	}
	if !proto.Equal(&flashlightv1.MapValue{Fields: got.GetFields()}, fixture.bodies[version].payload) {
		tb.Fatal("document fields changed during round trip")
	}
}

func formatQuery(country string, limit uint32) *flashlightv1.QueryRequest {
	return &flashlightv1.QueryRequest{
		Collection:  formatCollection,
		Index:       formatIndex.Name,
		EqualPrefix: []*flashlightv1.Scalar{{Value: &flashlightv1.Scalar_StringValue{StringValue: country}}},
		PageSize:    limit,
	}
}

func exactFormatQuery(country string, total int64) *flashlightv1.QueryRequest {
	query := formatQuery(country, 2)
	scalar := func(value int64) *flashlightv1.Scalar {
		return &flashlightv1.Scalar{Value: &flashlightv1.Scalar_IntegerValue{IntegerValue: value}}
	}
	query.NextRange = &flashlightv1.Range{Lower: scalar(total), Upper: scalar(total + 1)}
	return query
}

func BenchmarkDocuments(b *testing.B) {
	for _, size := range formatSizes {
		b.Run(size.name, func(b *testing.B) {
			fixtures := makeFormatFixtures(b, formatSeedCount, size.lines)
			b.Run("get", func(b *testing.B) { runFormatRead(b, fixtures, false, nil) })
			b.Run("get-metadata", func(b *testing.B) { runFormatRead(b, fixtures, false, &flashlightv1.DocumentMask{}) })
			b.Run("batch-get", func(b *testing.B) { runFormatBatchGet(b, fixtures) })
			b.Run("query", func(b *testing.B) { runFormatRead(b, fixtures, true, nil) })
			b.Run("check-update-time", func(b *testing.B) { runFormatCheckUpdateTime(b, fixtures) })
			b.Run("apply-no-index", func(b *testing.B) { runFormatApply(b, fixtures, false) })
			b.Run("apply-indexed", func(b *testing.B) { runFormatApply(b, fixtures, true) })
			b.Run("index-rebuild", func(b *testing.B) { runFormatRebuild(b, fixtures) })
		})
	}
}

func runFormatRead(b *testing.B, fixtures []formatFixture, query bool, mask *flashlightv1.DocumentMask) {
	store := openFormatStore(b, filepath.Join(b.TempDir(), "db"), true)
	b.Cleanup(func() { closeFormatStore(b, store) })
	client, stop := startFormatClient(store)
	b.Cleanup(stop)
	updateTimes := seedFormatFixtures(b, client, fixtures)
	if query {
		if err := store.CreateIndex(b.Context(), formatIndex); err != nil {
			b.Fatal(err)
		}
		request := formatQuery("JP", formatQuerySize)
		call := func() {
			response, err := client.Query(b.Context(), connect.NewRequest(request))
			if err != nil || len(response.Msg.GetDocuments()) != formatQuerySize || response.Msg.GetNextPageToken() == "" {
				b.Fatalf("unexpected query result: %v", err)
			}
		}
		call()
		b.ReportAllocs()
		for b.Loop() {
			call()
		}
		b.ReportMetric(formatQuerySize, "docs/op")
		return
	}
	request := &flashlightv1.GetRequest{Key: fixtures[0].key, Mask: mask}
	warm, err := client.Get(b.Context(), connect.NewRequest(request))
	if err != nil {
		b.Fatal(err)
	}
	if mask == nil {
		assertFormatDocument(b, warm.Msg.GetDocument(), fixtures[0], 0, updateTimes[0])
	} else if doc := warm.Msg.GetDocument(); len(doc.GetFields()) != 0 || !proto.Equal(doc.GetUpdateTime(), updateTimes[0]) {
		b.Fatalf("unexpected metadata response: %v", doc)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := client.Get(b.Context(), connect.NewRequest(request)); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(1, "docs/op")
}

func runFormatBatchGet(b *testing.B, fixtures []formatFixture) {
	store := openFormatStore(b, filepath.Join(b.TempDir(), "db"), true)
	b.Cleanup(func() { closeFormatStore(b, store) })
	client, stop := startFormatClient(store)
	b.Cleanup(stop)
	seedFormatFixtures(b, client, fixtures)
	req := &flashlightv1.BatchGetRequest{Keys: make([]*flashlightv1.DocumentKey, formatQuerySize)}
	for i := range req.Keys {
		req.Keys[i] = fixtures[i].key
	}
	get := func() {
		res, err := client.BatchGet(b.Context(), connect.NewRequest(req))
		if err != nil || len(res.Msg.GetResults()) != len(req.Keys) {
			b.Fatalf("unexpected BatchGet response: %v, %v", res, err)
		}
	}
	get()
	b.ReportAllocs()
	for b.Loop() {
		get()
	}
	b.ReportMetric(float64(len(req.Keys)), "docs/op")
}

func runFormatCheckUpdateTime(b *testing.B, fixtures []formatFixture) {
	store := openFormatStore(b, filepath.Join(b.TempDir(), "db"), true)
	b.Cleanup(func() { closeFormatStore(b, store) })
	client, stop := startFormatClient(store)
	b.Cleanup(stop)
	updateTimes := seedFormatFixtures(b, client, fixtures)
	request := &flashlightv1.ApplyRequest{Operations: make([]*flashlightv1.Operation, formatBatchSize)}
	for i := range request.Operations {
		request.Operations[i] = &flashlightv1.Operation{
			Key: fixtures[i].key,
			Change: &flashlightv1.Operation_Check{Check: &flashlightv1.Check{
				CurrentDocument: formatUpdatePrecondition(updateTimes[i]),
			}},
		}
	}
	check := func() {
		response, err := client.Apply(b.Context(), connect.NewRequest(request))
		if err != nil || len(response.Msg.GetUpdateTimes()) != 0 {
			b.Fatalf("unexpected update time check result: %v, %v", response, err)
		}
	}
	check()
	b.ReportAllocs()
	for b.Loop() {
		check()
	}
	b.ReportMetric(formatBatchSize, "docs/op")
}

func runFormatApply(b *testing.B, fixtures []formatFixture, indexed bool) {
	store := openFormatStore(b, filepath.Join(b.TempDir(), "db"), true)
	b.Cleanup(func() { closeFormatStore(b, store) })
	client, stop := startFormatClient(store)
	b.Cleanup(stop)
	updateTimes := seedFormatFixtures(b, client, fixtures)
	if indexed {
		if err := store.CreateIndex(b.Context(), formatIndex); err != nil {
			b.Fatal(err)
		}
	}
	var requests [2]*flashlightv1.ApplyRequest
	var conditions [2][]*flashlightv1.Precondition_UpdateTime
	for version := range requests {
		requests[version], conditions[version] = prepareFormatApply(fixtures[:formatBatchSize], version, true)
	}
	update := func(version int) {
		for i, condition := range conditions[version] {
			condition.UpdateTime = updateTimes[i]
		}
		response, err := client.Apply(b.Context(), connect.NewRequest(requests[version]))
		if err != nil {
			b.Fatal(err)
		}
		updateTimes = response.Msg.GetUpdateTimes()
		if len(updateTimes) != formatBatchSize {
			b.Fatalf("apply returned %d update times, want %d", len(updateTimes), formatBatchSize)
		}
	}
	version := 1
	update(version)
	b.ReportAllocs()
	for b.Loop() {
		version = 1 - version
		update(version)
	}
	b.ReportMetric(formatBatchSize, "docs/op")
}

func runFormatRebuild(b *testing.B, fixtures []formatFixture) {
	store := openFormatStore(b, filepath.Join(b.TempDir(), "db"), true)
	b.Cleanup(func() { closeFormatStore(b, store) })
	client, stop := startFormatClient(store)
	b.Cleanup(stop)
	seedFormatFixtures(b, client, fixtures)
	if err := store.CreateIndex(b.Context(), formatIndex); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := store.RebuildIndex(b.Context(), formatCollection, formatIndex.Name); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(fixtures)), "docs/op")
}

func closeFormatStore(tb testing.TB, store *tarpstore.Store) {
	tb.Helper()
	if err := store.Close(); err != nil {
		tb.Fatal(err)
	}
}

func TestDocumentFormatStorage(t *testing.T) {
	for _, size := range formatSizes {
		t.Run(size.name, func(t *testing.T) {
			fixtures := makeFormatFixtures(t, formatSeedCount, size.lines)
			// The input body size is the serialized Protobuf MapValue.
			// Tarp metrics and closed-directory bytes include on-disk framing.
			var inputBodyBytes int
			for _, fixture := range fixtures {
				inputBodyBytes += fixture.bodies[0].size
			}
			for _, indexed := range []bool{false, true} {
				dir := filepath.Join(t.TempDir(), "db")
				store := openFormatStore(t, dir, true)
				t.Cleanup(func() {
					if store != nil {
						closeFormatStore(t, store)
					}
				})
				client, stop := startFormatClient(store)
				t.Cleanup(stop)
				seedFormatFixtures(t, client, fixtures)
				stop()
				if indexed {
					if err := store.CreateIndex(t.Context(), formatIndex); err != nil {
						t.Fatal(err)
					}
				}
				stats := store.Stats()
				if stats.LiveKeys < uint64(len(fixtures)) {
					t.Fatalf("live keys %d below document count %d", stats.LiveKeys, len(fixtures))
				}
				closeFormatStore(t, store)
				store = nil
				apparentBytes, err := formatDirectoryBytes(dir)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("storage size=%s indexed=%t docs=%d input_body_bytes=%d live_record_bytes=%d selected_data_bytes=%d files_bytes=%d",
					size.name, indexed, len(fixtures), inputBodyBytes, stats.LiveRecordBytes, stats.SelectedDataBytes, apparentBytes)
			}
		})
	}
}

func formatDirectoryBytes(dir string) (int64, error) {
	var total int64
	err := fs.WalkDir(os.DirFS(dir), ".", func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

func TestDocumentFormatRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	fixtures := makeFormatFixtures(t, 3, formatSizes[0].lines)
	store := openFormatStore(t, dir, true)
	t.Cleanup(func() {
		if store != nil {
			closeFormatStore(t, store)
		}
	})
	client, stop := startFormatClient(store)
	t.Cleanup(stop)
	updateTimes := seedFormatFixtures(t, client, fixtures)
	if err := store.CreateIndex(t.Context(), formatIndex); err != nil {
		t.Fatal(err)
	}
	first := fixtures[0]
	checkFormatQuery(t, client, exactFormatQuery("JP", formatExactTotal), first, 0, updateTimes[0])
	request, conditions := prepareFormatApply(fixtures[:1], 1, true)
	conditions[0].UpdateTime = updateTimes[0]
	updateTime := applyFormatRequest(t, client, request)[0]
	if response, err := client.Query(t.Context(), connect.NewRequest(exactFormatQuery("JP", formatExactTotal))); err != nil || len(response.Msg.GetDocuments()) != 0 {
		t.Fatalf("old index key survived replacement: %v", err)
	}
	checkFormatQuery(t, client, exactFormatQuery("US", formatExactTotal+1), first, 1, updateTime)
	stop()
	closeFormatStore(t, store)
	store = nil
	store = openFormatStore(t, dir, false)
	client, stop = startFormatClient(store)
	t.Cleanup(stop)

	got, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: first.key}))
	if err != nil {
		t.Fatal(err)
	}
	assertFormatDocument(t, got.Msg.GetDocument(), first, 1, updateTime)
	list, err := client.List(t.Context(), connect.NewRequest(&flashlightv1.ListRequest{Collection: formatCollection, PageSize: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Msg.GetDocuments()) != 1 || list.Msg.GetNextPageToken() == "" {
		t.Fatalf("unexpected List page: %v", list.Msg)
	}
	assertFormatDocument(t, list.Msg.GetDocuments()[0], first, 1, updateTime)
	checkFormatQuery(t, client, exactFormatQuery("US", formatExactTotal+1), first, 1, updateTime)
	deleteDoc := &flashlightv1.Delete{CurrentDocument: formatUpdatePrecondition(updateTime)}
	applyFormatRequest(t, client, &flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{{
		Key:    first.key,
		Change: &flashlightv1.Operation_Delete{Delete: deleteDoc},
	}}})
	response, err := client.Query(t.Context(), connect.NewRequest(exactFormatQuery("US", formatExactTotal+1)))
	if err != nil || len(response.Msg.GetDocuments()) != 0 {
		t.Fatalf("index key survived deletion: %v", err)
	}
}

func checkFormatQuery(t *testing.T, client flashlightv1connect.DocumentServiceClient, request *flashlightv1.QueryRequest, fixture formatFixture, version int, updateTime *timestamppb.Timestamp) {
	t.Helper()
	result, err := client.Query(t.Context(), connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Msg.GetDocuments()) != 1 || result.Msg.GetNextPageToken() != "" {
		t.Fatalf("exact query returned %d documents (token %q)", len(result.Msg.GetDocuments()), result.Msg.GetNextPageToken())
	}
	assertFormatDocument(t, result.Msg.GetDocuments()[0], fixture, version, updateTime)
}
