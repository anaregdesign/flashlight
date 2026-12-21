package connectapi_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/documenttest"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestConditionalApplyAndReopen(t *testing.T) {
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, nil, nil); err != nil {
		t.Fatal(err)
	}
	store := openTestStore(t, space)
	client := testClient(store)
	ctx := t.Context()
	body := " { \"number\": 90071992547409931234567890 } "
	account := &pb.DocumentKey{Collection: "accounts", Id: "account"}
	session := &pb.DocumentKey{Collection: "sessions", Id: "session"}
	created := apply(t, client, putIfAbsent(account, body))
	accountDoc, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: account}))
	if err != nil || !proto.Equal(documenttest.Fields(accountDoc.Msg.Document), documenttest.Object(body)) {
		t.Fatalf("Get did not preserve the typed document: %v, %v", accountDoc, err)
	}
	if !proto.Equal(created, accountDoc.Msg.Document.GetUpdateTime()) {
		t.Fatal("Get and Apply returned different update times")
	}
	if !proto.Equal(accountDoc.Msg.Document.GetCreateTime(), created) {
		t.Fatal("creation time differs from the first update time")
	}

	stale := staleUpdateTime(created)
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{
		putIfAbsent(session, "{}"), putIfUpdateTimeMatches(account, stale, "{}"),
	}}))
	requireCode(t, err, connect.CodeAborted)
	_, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: session}))
	requireCode(t, err, connect.CodeNotFound)

	updateTime := apply(t, client, putIfAbsent(session, "{}"), putIfUpdateTimeMatches(account, created, "{\"active\":true}"))
	if updateTime.GetNanos()%1000 != 0 || updateTime.CheckValid() != nil {
		t.Fatalf("invalid update time: %v", updateTime)
	}
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			_, err := client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "test",
				Batch: []*pb.Operation{putIfUpdateTimeMatches(session, updateTime, "{\"used\":true}")},
			}))
			results <- err
		}()
	}
	winners := 0
	for range cap(results) {
		if err := <-results; err == nil {
			winners++
		} else {
			requireCode(t, err, connect.CodeAborted)
		}
	}
	if winners != 1 {
		t.Fatalf("got %d successful writes, want 1", winners)
	}

	client = testClient(openTestStore(t, space))
	accountDoc, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: account}))
	if err != nil || !proto.Equal(updateTime, accountDoc.Msg.Document.GetUpdateTime()) {
		t.Fatalf("acknowledged batch did not survive reopen: %v, %v", accountDoc, err)
	}
	if !proto.Equal(accountDoc.Msg.Document.GetCreateTime(), created) {
		t.Fatal("replacement changed the creation time")
	}
	apply(t, client, deleteOperation(account, updateTime))
	recreated := apply(t, client, putIfAbsent(account, "{}"))
	if proto.Equal(recreated, updateTime) {
		t.Fatal("recreated key reused an old update time")
	}
	for _, op := range []*pb.Operation{
		putIfUpdateTimeMatches(account, updateTime, "{}"),
		deleteOperation(account, updateTime),
	} {
		_, err := client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{op}}))
		requireCode(t, err, connect.CodeAborted)
	}
}

func TestApplyReturnsSharedPutUpdateTime(t *testing.T) {
	for _, wire := range []struct {
		name string
		opts []connect.ClientOption
	}{
		{name: "binary"},
		{name: "ProtoJSON", opts: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(wire.name, func(t *testing.T) {
			client := testClient(newTestStore(t), wire.opts...)
			items := &pb.DocumentKey{Collection: "items", Id: "old"}
			guard := &pb.DocumentKey{Collection: "guards", Id: "account"}
			first := &pb.DocumentKey{Collection: "items", Id: "z"}
			second := &pb.DocumentKey{Collection: "items2", Id: "a"}
			old := apply(t, client, putIfAbsent(items, "{}"), putIfAbsent(guard, `{"enabled":true}`))
			newUpdateTime := apply(t, client, putIfAbsent(first, "{}"), deleteOperation(items, old), checkUpdateTime(guard, old), putIfAbsent(second, "{}"))
			if newUpdateTime.CheckValid() != nil {
				t.Fatalf("invalid update time: %v", newUpdateTime)
			}
			for _, key := range []*pb.DocumentKey{first, second} {
				response, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
				if err != nil {
					t.Fatal(err)
				}
				if !proto.Equal(response.Msg.GetDocument().GetUpdateTime(), newUpdateTime) {
					t.Errorf("update time does not match %v", key)
				}
			}
			_, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: items}))
			requireCode(t, err, connect.CodeNotFound)
			checked, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: guard}))
			if err != nil || !proto.Equal(checked.Msg.GetDocument().GetUpdateTime(), old) || !proto.Equal(documenttest.Fields(checked.Msg.GetDocument()), documenttest.Object(`{"enabled":true}`)) {
				t.Fatalf("Apply changed the checked document: %v, %v", checked, err)
			}
			if updateTime := apply(t, client, checkUpdateTime(guard, old)); updateTime != nil {
				t.Fatalf("read-only Apply returned an update time: %v", updateTime)
			}
			if updateTime := apply(t, client, deleteOperation(first, newUpdateTime), checkUpdateTime(guard, old)); updateTime != nil {
				t.Fatalf("Delete and Check Apply returned an update time: %v", updateTime)
			}
		})
	}
}

func TestListCursor(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	ctx := t.Context()
	for _, id := range []string{"z", "a-", "a"} {
		apply(t, client, putIfAbsent(&pb.DocumentKey{Collection: "items", Id: id}, "{}"))
	}
	apply(t, client, putIfAbsent(&pb.DocumentKey{Collection: "items2", Id: "a"}, "{}"))

	request := &pb.ListRequest{Namespace: "test", Collection: "items", PageSize: 1}
	for i, want := range []string{"a", "a-", "z"} {
		page, err := client.List(ctx, connect.NewRequest(request))
		if err != nil || len(page.Msg.Documents) != 1 || page.Msg.Documents[0].Key.Id != want {
			t.Fatalf("unexpected page for ID %q: %v, %v", want, page, err)
		}
		request.PageToken = page.Msg.NextPageToken
		if (request.PageToken == "") != (i == 2) {
			t.Fatalf("unexpected continuation after %q", want)
		}
		if i == 0 {
			_, err := client.List(ctx, connect.NewRequest(&pb.ListRequest{Namespace: "test",
				Collection: "items2", PageToken: request.PageToken,
			}))
			requireCode(t, err, connect.CodeInvalidArgument)
		}
	}
}

func TestListResponseLimitPreservesOrderAcrossPages(t *testing.T) {
	store := newTestStore(t)
	collection := strings.Repeat("c", document.MaxCollectionBytes)
	idSuffix := strings.Repeat("i", document.MaxIDBytes-2)
	body := `{"payload":"` + strings.Repeat("x", document.MaxBodyBytes-64) + `"}`
	const count = 18
	operations := make([]*pb.Operation, count)
	wantIDs := make([]string, count)
	for i := range operations {
		id := fmt.Sprintf("%02d", i) + idSuffix
		wantIDs[i] = id
		operations[count-1-i] = putIfAbsent(&pb.DocumentKey{Collection: collection, Id: id}, body)
	}
	client := testClient(store)
	for ops := range slices.Chunk(operations, 8) {
		apply(t, client, ops...)
	}

	for _, test := range []struct {
		name string
		json bool
	}{
		{name: "binary Protobuf"},
		{name: "ProtoJSON", json: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := []connect.ClientOption{connect.WithReadMaxBytes(connectapi.MaxMessageBytes)}
			if test.json {
				options = append(options, connect.WithProtoJSON())
			}
			client := testClient(store, options...)
			request := &pb.ListRequest{Namespace: "test", Collection: collection, PageSize: count}
			seen := 0
			for {
				response, err := client.List(t.Context(), connect.NewRequest(request))
				if err != nil {
					t.Fatal(err)
				}
				docs := response.Msg.GetDocuments()
				next := response.Msg.GetNextPageToken()
				if len(docs) == 0 || len(docs) > count-seen {
					t.Fatalf("page returned %d documents after %d of %d", len(docs), seen, count)
				}
				if seen == 0 {
					if next == "" {
						t.Fatal("expected a continuation for a result larger than the message limit")
					}
					metadata := &pb.ListRequest{Namespace: "test", Collection: collection, Mask: &pb.DocumentMask{}, PageToken: next}
					tail, err := client.List(t.Context(), connect.NewRequest(metadata))
					if err != nil || tail.Msg.GetNextPageToken() != "" || len(tail.Msg.GetDocuments()) != count-len(docs) {
						t.Fatalf("metadata continuation: %v, %v", tail, err)
					}
					for i, doc := range tail.Msg.GetDocuments() {
						if doc.GetKey().GetId() != wantIDs[len(docs)+i] || len(doc.GetFields()) != 0 {
							t.Fatalf("unexpected metadata after continuation: %v", doc)
						}
					}
					metadata.PageToken = ""
					projected, err := client.List(t.Context(), connect.NewRequest(metadata))
					if err != nil || projected.Msg.GetNextPageToken() != "" || len(projected.Msg.GetDocuments()) != count {
						t.Fatalf("metadata-only list should fit in one page: %v, %v", projected, err)
					}
				}
				for _, doc := range docs {
					if got := doc.GetKey().GetId(); got != wantIDs[seen] {
						t.Fatalf("document %d has ID %q, want %q", seen, got, wantIDs[seen])
					}
					seen++
				}
				if next == "" {
					break
				}
				request.PageToken = next
			}
			if seen != count {
				t.Fatalf("read %d documents, want %d", seen, count)
			}
		})
	}
}

func TestApplyRejectsInvalidTypedObjects(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &pb.DocumentKey{Collection: "items", Id: "doc"}
	for _, body := range []*pb.MapValue{
		nil,
		{Fields: map[string]*pb.Value{"empty": {}}},
		{Fields: map[string]*pb.Value{"decimal": {Kind: &pb.Value_DecimalValue{DecimalValue: "01"}}}},
		{Fields: map[string]*pb.Value{"double": {Kind: &pb.Value_DoubleValue{DoubleValue: math.Inf(1)}}}},
		{Fields: map[string]*pb.Value{"date": {Kind: &pb.Value_DateValue{DateValue: &date.Date{Year: 2026, Month: 2, Day: 29}}}}},
		{Fields: map[string]*pb.Value{"date": {Kind: &pb.Value_DateValue{DateValue: &date.Date{Month: 2, Day: 29}}}}},
	} {
		op := putIfAbsent(key, "{}")
		op.GetPut().Body = body
		_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test",
			Batch: []*pb.Operation{op},
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	_, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestApplyConditionsAndStatus(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &pb.DocumentKey{Collection: "items", Id: "doc"}
	missing := &pb.DocumentKey{Collection: "items", Id: "missing"}
	updateTime := apply(t, client, putIfAbsent(key, `{}`))
	stale := staleUpdateTime(updateTime)
	withoutCondition := &pb.Operation{
		Key:             key,
		CurrentDocument: &pb.Precondition{},
		Change:          &pb.Operation_Put{Put: &pb.Put{Body: &pb.MapValue{}}},
	}
	for _, test := range []struct {
		name       string
		operations []*pb.Operation
		code       connect.Code
	}{
		{"empty batch", nil, connect.CodeInvalidArgument},
		{"missing change", []*pb.Operation{{Key: key}}, connect.CodeInvalidArgument},
		{"empty put precondition", []*pb.Operation{withoutCondition}, connect.CodeInvalidArgument},
		{"epoch update time", []*pb.Operation{putIfUpdateTimeMatches(key, &timestamppb.Timestamp{}, `{}`)}, connect.CodeAborted},
		{"unaligned put update time", []*pb.Operation{putIfUpdateTimeMatches(key, &timestamppb.Timestamp{Nanos: 1}, `{}`)}, connect.CodeInvalidArgument},
		{"unaligned delete update time", []*pb.Operation{deleteOperation(key, &timestamppb.Timestamp{Nanos: 1})}, connect.CodeInvalidArgument},
		{"missing check condition", []*pb.Operation{{
			Key: key, Change: &pb.Operation_Check{Check: &pb.Check{}},
		}}, connect.CodeInvalidArgument},
		{"unaligned checked update time", []*pb.Operation{checkUpdateTime(key, &timestamppb.Timestamp{Nanos: 1})}, connect.CodeInvalidArgument},
		{"duplicate key", []*pb.Operation{putIfUpdateTimeMatches(key, updateTime, `{"changed":true}`), deleteOperation(key, updateTime)}, connect.CodeInvalidArgument},
		{"duplicate key with check", []*pb.Operation{checkUpdateTime(key, updateTime), deleteOperation(key, updateTime)}, connect.CodeInvalidArgument},
		{"key exists", []*pb.Operation{putIfAbsent(key, `{}`)}, connect.CodeAlreadyExists},
		{"put missing document", []*pb.Operation{putIfUpdateTimeMatches(missing, updateTime, `{}`)}, connect.CodeNotFound},
		{"delete missing document", []*pb.Operation{deleteOperation(missing, updateTime)}, connect.CodeNotFound},
		{"missing checked document", []*pb.Operation{checkUpdateTime(missing, updateTime)}, connect.CodeNotFound},
		{"stale checked update time", []*pb.Operation{checkUpdateTime(key, stale)}, connect.CodeAborted},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: test.operations}))
			requireCode(t, err, test.code)
		})
	}
	doc, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(doc.Msg.GetDocument().GetUpdateTime(), updateTime) {
		t.Fatal("failed requests changed the document")
	}
}

func TestApplyJSONRejectsMultipleConditions(t *testing.T) {
	_, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", newTestStore(t))})
	body := `{"namespace":"test","batch":[{"key":{"collection":"items","id":"doc"},"put":{"body":{}},"currentDocument":{"exists":false,"updateTime":"2024-01-01T00:00:00Z"}}]}`
	request := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_argument"`) {
		t.Fatalf("got HTTP %d with body %s, want invalid_argument", response.Code, response.Body)
	}
}

// A reserved field must never substitute for batch, even on a valid
// namespace. Reject the request before touching a document.
func TestApplyRejectsReservedBatchField(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	key := &pb.DocumentKey{Collection: "items", Id: "new"}

	t.Run("binary", func(t *testing.T) {
		encoded, err := proto.Marshal(putIfAbsent(key, "{}"))
		if err != nil {
			t.Fatal(err)
		}
		request := &pb.ApplyRequest{Namespace: "test"}
		request.ProtoReflect().SetUnknown(protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), encoded))
		_, err = client.Apply(t.Context(), connect.NewRequest(request))
		requireCode(t, err, connect.CodeInvalidArgument)
		_, err = client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
		requireCode(t, err, connect.CodeNotFound)
	})
	t.Run("ProtoJSON", func(t *testing.T) {
		_, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", store)})
		body := `{"namespace":"test","operations":[{"key":{"collection":"items","id":"new"},"put":{"body":{}},"currentDocument":{"exists":false}}]}`
		request := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Connect-Protocol-Version", "1")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_argument"`) {
			t.Fatalf("Apply returned HTTP %d: %s", response.Code, response.Body)
		}
		_, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
		requireCode(t, err, connect.CodeNotFound)
	})
}

func TestApplyAndListLimits(t *testing.T) {
	client := testClient(newTestStore(t))
	collection := strings.Repeat("x", document.MaxCollectionBytes)
	id := strings.Repeat("y", document.MaxIDBytes)
	key := &pb.DocumentKey{Collection: collection, Id: id}
	body := largeFixtureBody(0)
	updateTime := apply(t, client, putIfAbsent(key, body))
	deepBody := strings.Repeat(`{"v":`, document.MaxValueDepth) + "0" + strings.Repeat("}", document.MaxValueDepth)
	updateTime = apply(t, client, putIfUpdateTimeMatches(key, updateTime, deepBody))
	for _, test := range []struct {
		operation *pb.Operation
		code      connect.Code
	}{
		{putIfAbsent(&pb.DocumentKey{Collection: collection + "x", Id: id}, `{}`), connect.CodeInvalidArgument},
		{putIfAbsent(&pb.DocumentKey{Collection: collection, Id: id + "y"}, `{}`), connect.CodeInvalidArgument},
		{putIfUpdateTimeMatches(key, updateTime, largeFixtureBody(1)), connect.CodeResourceExhausted},
		{putIfUpdateTimeMatches(key, updateTime, `{"v":`+deepBody+`}`), connect.CodeResourceExhausted},
	} {
		_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{test.operation}}))
		requireCode(t, err, test.code)
	}

	batch := make([]*pb.Operation, document.MaxOperations+1)
	for i := range batch {
		key := &pb.DocumentKey{Collection: collection, Id: fmt.Sprintf("id-%02d", i)}
		batch[i] = putIfAbsent(key, `{}`)
	}
	_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: batch}))
	requireCode(t, err, connect.CodeResourceExhausted)
	apply(t, client, batch[:document.MaxOperations]...)
	_, err = client.List(t.Context(), connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: collection, PageSize: document.MaxPageSize}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(t.Context(), connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: collection, PageSize: document.MaxPageSize + 1}))
	requireCode(t, err, connect.CodeResourceExhausted)
}

func TestApplyEncodedRequestLimit(t *testing.T) {
	store := &applyCounter{}
	client := testClient(store)
	body := largeFixtureBody(0)
	request := &pb.ApplyRequest{Namespace: "test"}
	for i := range connectapi.MaxMessageBytes / document.MaxBodyBytes {
		key := &pb.DocumentKey{Collection: "items", Id: fmt.Sprintf("id-%02d", i)}
		request.Batch = append(request.Batch, putIfAbsent(key, body))
	}
	last := request.Batch[len(request.Batch)-1].GetPut()
	over := proto.Size(request) - connectapi.MaxMessageBytes
	last.Body = documenttest.Object(largeFixtureBody(-over))
	if size := proto.Size(request); size != connectapi.MaxMessageBytes {
		t.Fatalf("encoded request has %d bytes, want %d", size, connectapi.MaxMessageBytes)
	}
	if _, err := client.Apply(t.Context(), connect.NewRequest(request)); err != nil {
		t.Fatal(err)
	}
	last.Body = documenttest.Object(largeFixtureBody(1 - over))
	_, err := client.Apply(t.Context(), connect.NewRequest(request))
	requireCode(t, err, connect.CodeResourceExhausted)
	gzipClient := testClient(store, connect.WithSendGzip())
	_, err = gzipClient.Apply(t.Context(), connect.NewRequest(request))
	requireCode(t, err, connect.CodeResourceExhausted)
	if store.calls != 1 {
		t.Fatalf("transport passed %d requests to storage, want one", store.calls)
	}
}

type applyCounter struct {
	document.Store
	calls int
}

func (s *applyCounter) Apply(context.Context, []document.Operation) (*document.UpdateTime, error) {
	s.calls++
	return nil, nil
}

func largeFixtureBody(extra int) string {
	value := strings.Repeat("z", document.MaxBodyBytes)
	sample := `{"v":"` + value + `"}`
	overhead := proto.Size(documenttest.Object(sample)) - len(value)
	return `{"v":"` + value[:len(value)-overhead+extra] + `"}`
}

func TestApplyReportsUnknownCommit(t *testing.T) {
	client := testClient(unknownCommitStore{})
	key := &pb.DocumentKey{Collection: "items", Id: "doc"}
	_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{putIfAbsent(key, `{}`)}}))
	connectErr, ok := err.(*connect.Error)
	if !ok || connectErr.Code() != connect.CodeUnavailable {
		t.Fatalf("got %v, want an unavailable Connect error", err)
	}
	if len(connectErr.Details()) != 1 {
		t.Fatalf("got %d details, want one", len(connectErr.Details()))
	}
	detail, err := connectErr.Details()[0].Value()
	if _, ok := detail.(*pb.CommitOutcomeUnknown); err != nil || !ok {
		t.Fatalf("got detail %v and error %v, want CommitOutcomeUnknown", detail, err)
	}
}

type unknownCommitStore struct{ document.Store }

func (unknownCommitStore) Apply(context.Context, []document.Operation) (*document.UpdateTime, error) {
	return nil, document.ErrUnknownCommit
}

func newTestStore(t *testing.T, indexes ...document.IndexDefinition) *hitchstore.Store {
	t.Helper()
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, indexes, nil); err != nil {
		t.Fatal(err)
	}
	return openTestStore(t, space)
}

func openTestStore(t *testing.T, space *hitchtest.Space) *hitchstore.Store {
	t.Helper()
	store, err := hitchstore.Open(t.Context(), space, nil)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func testClient(store document.Store, options ...connect.ClientOption) pbconnect.DocumentServiceClient {
	path, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", store)})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	client := &http.Client{Transport: handlerTransport{handler: mux}}
	return pbconnect.NewDocumentServiceClient(client, "http://flashlight.test", options...)
}

type handlerTransport struct {
	handler http.Handler
}

func (transport handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func apply(t *testing.T, client pbconnect.DocumentServiceClient, operations ...*pb.Operation) *timestamppb.Timestamp {
	t.Helper()
	response, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: operations}))
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg.GetUpdateTime()
}

func putIfAbsent(key *pb.DocumentKey, body string) *pb.Operation {
	return &pb.Operation{
		Key:             key,
		CurrentDocument: mustNotExist(),
		Change: &pb.Operation_Put{
			Put: &pb.Put{Body: documenttest.Object(body)},
		},
	}
}

func putIfUpdateTimeMatches(key *pb.DocumentKey, expected *timestamppb.Timestamp, body string) *pb.Operation {
	return &pb.Operation{
		Key:             key,
		CurrentDocument: updatesAt(expected),
		Change: &pb.Operation_Put{
			Put: &pb.Put{Body: documenttest.Object(body)},
		},
	}
}

func deleteOperation(key *pb.DocumentKey, expected *timestamppb.Timestamp) *pb.Operation {
	return &pb.Operation{
		Key:             key,
		CurrentDocument: updatesAt(expected),
		Change: &pb.Operation_Delete{
			Delete: &pb.Delete{},
		},
	}
}

func checkUpdateTime(key *pb.DocumentKey, expected *timestamppb.Timestamp) *pb.Operation {
	return &pb.Operation{
		Key:             key,
		CurrentDocument: updatesAt(expected),
		Change: &pb.Operation_Check{
			Check: &pb.Check{},
		},
	}
}

func mustNotExist() *pb.Precondition {
	return &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: false}}
}

func updatesAt(expected *timestamppb.Timestamp) *pb.Precondition {
	return &pb.Precondition{ConditionType: &pb.Precondition_UpdateTime{UpdateTime: expected}}
}

func staleUpdateTime(update *timestamppb.Timestamp) *timestamppb.Timestamp {
	return &timestamppb.Timestamp{Seconds: update.GetSeconds() - 1, Nanos: update.GetNanos()}
}

func requireCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if got := connect.CodeOf(err); got != want {
		t.Fatalf("got %v, want %v (error %v)", got, want, err)
	}
}

func TestNamespaceIsolation(t *testing.T) {
	ctx := t.Context()
	registry := connectapi.Registry{}
	for _, name := range []string{"blog", "sns"} {
		registry[name] = document.NewService(name, newTestStore(t))
	}
	_, handler := connectapi.NewHandler(registry)
	client := pbconnect.NewDocumentServiceClient(&http.Client{Transport: handlerTransport{handler: handler}}, "http://flashlight.test")
	key := &pb.DocumentKey{Collection: "users", Id: "one"}
	for name, code := range map[string]connect.Code{"": connect.CodeInvalidArgument, "missing": connect.CodeNotFound} {
		_, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Namespace: name}))
		requireCode(t, err, code)
	}
	for name := range registry {
		_, err := client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: name, Batch: []*pb.Operation{
			putIfAbsent(key, fmt.Sprintf(`{"owner":%q}`, name)),
			putIfAbsent(&pb.DocumentKey{Collection: "users", Id: "two"}, "{}"),
		}}))
		if err != nil {
			t.Fatal(err)
		}
	}
	for name := range registry {
		result, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: name, Key: key}))
		if err != nil || !proto.Equal(documenttest.Fields(result.Msg.Document), documenttest.Object(fmt.Sprintf(`{"owner":%q}`, name))) {
			t.Fatalf("read %s: %v %v", name, result, err)
		}
	}
	page, err := client.List(ctx, connect.NewRequest(&pb.ListRequest{Namespace: "blog", Collection: "users", PageSize: 1}))
	if err != nil || page.Msg.NextPageToken == "" {
		t.Fatalf("first page: %v %v", page, err)
	}
	_, err = client.List(ctx, connect.NewRequest(&pb.ListRequest{Namespace: "sns", Collection: "users", PageToken: page.Msg.NextPageToken}))
	requireCode(t, err, connect.CodeInvalidArgument)
}
