package connectapi_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
)

func TestConditionalApplyAndReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	store := initializeTestStore(t, dir)
	client := testClient(store)
	ctx := t.Context()
	body := " { \"number\": 90071992547409931234567890 } "
	account := &flashlightv1.DocumentKey{Collection: "accounts", Id: "account"}
	session := &flashlightv1.DocumentKey{Collection: "sessions", Id: "session"}
	created := apply(t, client, putIfAbsent(account, body))
	accountDoc, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: account}))
	if err != nil || string(accountDoc.Msg.Document.JsonBody) != body {
		t.Fatalf("Get did not preserve the original JSON: %v, %v", accountDoc, err)
	}
	if !bytes.Equal(created[0], accountDoc.Msg.Document.Revision) {
		t.Fatal("Get and Apply returned different revisions")
	}

	stale := bytes.Clone(created[0])
	stale[0] ^= 1
	_, err = client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{
		putIfAbsent(session, "{}"), putIfRevisionMatches(account, stale, "{}"),
	}}))
	requireCode(t, err, connect.CodeAborted)
	_, err = client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: session}))
	requireCode(t, err, connect.CodeNotFound)

	revisions := apply(t, client, putIfAbsent(session, "{}"), putIfRevisionMatches(account, created[0], "{\"active\":true}"))
	if len(revisions) != 2 {
		t.Fatalf("got %d revisions, want 2", len(revisions))
	}
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			_, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
				Operations: []*flashlightv1.Operation{putIfRevisionMatches(session, revisions[0], "{\"used\":true}")},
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

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	client = testClient(openTestStore(t, dir))
	accountDoc, err = client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: account}))
	if err != nil || !bytes.Equal(revisions[1], accountDoc.Msg.Document.Revision) {
		t.Fatalf("acknowledged batch did not survive reopen: %v, %v", accountDoc, err)
	}
	apply(t, client, deleteOperation(account, revisions[1]))
	recreated := apply(t, client, putIfAbsent(account, "{}"))
	if bytes.Equal(recreated[0], revisions[1]) {
		t.Fatal("recreated key reused an old revision")
	}
	for _, op := range []*flashlightv1.Operation{
		putIfRevisionMatches(account, revisions[1], "{}"),
		deleteOperation(account, revisions[1]),
	} {
		_, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{op}}))
		requireCode(t, err, connect.CodeAborted)
	}
}

func TestApplyReturnsPutRevisionsInOrder(t *testing.T) {
	client := testClient(newTestStore(t))
	items := &flashlightv1.DocumentKey{Collection: "items", Id: "old"}
	guard := &flashlightv1.DocumentKey{Collection: "guards", Id: "account"}
	first := &flashlightv1.DocumentKey{Collection: "items", Id: "z"}
	second := &flashlightv1.DocumentKey{Collection: "items2", Id: "a"}
	old := apply(t, client, putIfAbsent(items, "{}"), putIfAbsent(guard, `{"enabled":true}`))
	newRevisions := apply(t, client, putIfAbsent(first, "{}"), deleteOperation(items, old[0]), checkRevision(guard, old[1]), putIfAbsent(second, "{}"))
	if len(newRevisions) != 2 {
		t.Fatalf("got %d revisions, want 2", len(newRevisions))
	}
	for i, key := range []*flashlightv1.DocumentKey{first, second} {
		response, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(response.Msg.GetDocument().GetRevision(), newRevisions[i]) {
			t.Errorf("revision %d does not match %v", i, key)
		}
	}
	_, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: items}))
	requireCode(t, err, connect.CodeNotFound)
	checked, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: guard}))
	if err != nil || !bytes.Equal(checked.Msg.GetDocument().GetRevision(), old[1]) || string(checked.Msg.GetDocument().GetJsonBody()) != `{"enabled":true}` {
		t.Fatalf("Apply changed the checked document: %v, %v", checked, err)
	}
	if revisions := apply(t, client, checkRevision(guard, old[1])); len(revisions) != 0 {
		t.Fatalf("read-only Apply returned %d revisions", len(revisions))
	}
}

func TestListCursor(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	ctx := t.Context()
	for _, id := range []string{"z", "a-", "a"} {
		apply(t, client, putIfAbsent(&flashlightv1.DocumentKey{Collection: "items", Id: id}, "{}"))
	}
	apply(t, client, putIfAbsent(&flashlightv1.DocumentKey{Collection: "items2", Id: "a"}, "{}"))

	request := &flashlightv1.ListRequest{Collection: "items", PageSize: 1}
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
			_, err := client.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{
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
	body := `{"payload":"` + strings.Repeat("x", document.MaxBodyBytes-len(`{"payload":""}`)) + `"}`
	const count = 14
	operations := make([]*flashlightv1.Operation, count)
	wantIDs := make([]string, count)
	for i := range operations {
		id := fmt.Sprintf("%02d", i) + idSuffix
		wantIDs[i] = id
		operations[count-1-i] = putIfAbsent(&flashlightv1.DocumentKey{Collection: collection, Id: id}, body)
	}
	apply(t, testClient(store), operations...)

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
			request := &flashlightv1.ListRequest{Collection: collection, PageSize: count}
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
				if test.json && seen == 0 && next == "" {
					t.Fatal("expected a continuation for a ProtoJSON result larger than the message limit")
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

func TestApplyRejectsInvalidJSONObjects(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "doc"}
	for _, body := range []string{`{"nested":[{"duplicate":1,"duplicate":2}]}`, `{} {}`, `[]`} {
		_, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{
			Operations: []*flashlightv1.Operation{putIfAbsent(key, body)},
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	_, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestApplyConditionsAndStatus(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "doc"}
	missing := &flashlightv1.DocumentKey{Collection: "items", Id: "missing"}
	revision := apply(t, client, putIfAbsent(key, `{}`))[0]
	stale := bytes.Clone(revision)
	stale[0] ^= 1
	withoutCondition := &flashlightv1.Operation{
		Key:    key,
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{JsonBody: []byte(`{}`)}},
	}
	for _, test := range []struct {
		name       string
		operations []*flashlightv1.Operation
		code       connect.Code
	}{
		{"empty batch", nil, connect.CodeInvalidArgument},
		{"missing change", []*flashlightv1.Operation{{Key: key}}, connect.CodeInvalidArgument},
		{"missing put condition", []*flashlightv1.Operation{withoutCondition}, connect.CodeInvalidArgument},
		{"missing put revision", []*flashlightv1.Operation{putIfRevisionMatches(key, nil, `{}`)}, connect.CodeInvalidArgument},
		{"short put revision", []*flashlightv1.Operation{putIfRevisionMatches(key, revision[:15], `{}`)}, connect.CodeInvalidArgument},
		{"missing delete revision", []*flashlightv1.Operation{deleteOperation(key, nil)}, connect.CodeInvalidArgument},
		{"short delete revision", []*flashlightv1.Operation{deleteOperation(key, revision[:15])}, connect.CodeInvalidArgument},
		{"missing checked revision", []*flashlightv1.Operation{checkRevision(key, nil)}, connect.CodeInvalidArgument},
		{"short checked revision", []*flashlightv1.Operation{checkRevision(key, revision[:15])}, connect.CodeInvalidArgument},
		{"duplicate key", []*flashlightv1.Operation{putIfRevisionMatches(key, revision, `{"changed":true}`), deleteOperation(key, revision)}, connect.CodeInvalidArgument},
		{"duplicate key with check", []*flashlightv1.Operation{checkRevision(key, revision), deleteOperation(key, revision)}, connect.CodeInvalidArgument},
		{"key exists", []*flashlightv1.Operation{putIfAbsent(key, `{}`)}, connect.CodeAlreadyExists},
		{"put missing document", []*flashlightv1.Operation{putIfRevisionMatches(missing, revision, `{}`)}, connect.CodeNotFound},
		{"delete missing document", []*flashlightv1.Operation{deleteOperation(missing, revision)}, connect.CodeNotFound},
		{"missing checked document", []*flashlightv1.Operation{checkRevision(missing, revision)}, connect.CodeNotFound},
		{"stale checked revision", []*flashlightv1.Operation{checkRevision(key, stale)}, connect.CodeAborted},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{Operations: test.operations}))
			requireCode(t, err, test.code)
		})
	}
	doc, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.Msg.GetDocument().GetRevision(), revision) {
		t.Fatal("failed requests changed the document")
	}
}

func TestApplyJSONRejectsMultipleConditions(t *testing.T) {
	_, handler := connectapi.NewHandler(document.NewService(newTestStore(t)))
	body := `{"operations":[{"key":{"collection":"items","id":"doc"},"put":{"jsonBody":"e30=","ifAbsent":{},"expectedRevision":"AAAAAAAAAAAAAAAAAAAAAA=="}}]}`
	request := httptest.NewRequest(http.MethodPost, flashlightv1connect.DocumentServiceApplyProcedure, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_argument"`) {
		t.Fatalf("got HTTP %d with body %s, want invalid_argument", response.Code, response.Body)
	}
}

func TestApplyAndListLimits(t *testing.T) {
	client := testClient(newTestStore(t))
	collection := strings.Repeat("x", document.MaxCollectionBytes)
	id := strings.Repeat("y", document.MaxIDBytes)
	key := &flashlightv1.DocumentKey{Collection: collection, Id: id}
	body := `{"v":"` + strings.Repeat("z", document.MaxBodyBytes-len(`{"v":""}`)) + `"}`
	revision := apply(t, client, putIfAbsent(key, body))[0]
	deepBody := strings.Repeat(`{"v":`, document.MaxJSONDepth) + "0" + strings.Repeat("}", document.MaxJSONDepth)
	revision = apply(t, client, putIfRevisionMatches(key, revision, deepBody))[0]
	for _, test := range []struct {
		operation *flashlightv1.Operation
		code      connect.Code
	}{
		{putIfAbsent(&flashlightv1.DocumentKey{Collection: collection + "x", Id: id}, `{}`), connect.CodeInvalidArgument},
		{putIfAbsent(&flashlightv1.DocumentKey{Collection: collection, Id: id + "y"}, `{}`), connect.CodeInvalidArgument},
		{putIfRevisionMatches(key, revision, body+" "), connect.CodeResourceExhausted},
		{putIfRevisionMatches(key, revision, `{"v":`+deepBody+`}`), connect.CodeResourceExhausted},
	} {
		_, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{test.operation}}))
		requireCode(t, err, test.code)
	}

	batch := make([]*flashlightv1.Operation, document.MaxOperations+1)
	for i := range batch {
		key := &flashlightv1.DocumentKey{Collection: collection, Id: fmt.Sprintf("id-%02d", i)}
		batch[i] = putIfAbsent(key, `{}`)
	}
	_, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{Operations: batch}))
	requireCode(t, err, connect.CodeResourceExhausted)
	apply(t, client, batch[:document.MaxOperations]...)
	_, err = client.List(t.Context(), connect.NewRequest(&flashlightv1.ListRequest{Collection: collection, PageSize: document.MaxPageSize}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.List(t.Context(), connect.NewRequest(&flashlightv1.ListRequest{Collection: collection, PageSize: document.MaxPageSize + 1}))
	requireCode(t, err, connect.CodeResourceExhausted)
}

func TestApplyEncodedRequestLimit(t *testing.T) {
	client := testClient(newTestStore(t))
	body := `{"v":"` + strings.Repeat("z", document.MaxBodyBytes-len(`{"v":""}`)) + `"}`
	request := &flashlightv1.ApplyRequest{}
	for i := range connectapi.MaxMessageBytes / document.MaxBodyBytes {
		key := &flashlightv1.DocumentKey{Collection: "items", Id: fmt.Sprintf("id-%02d", i)}
		request.Operations = append(request.Operations, putIfAbsent(key, body))
	}
	last := request.Operations[len(request.Operations)-1].GetPut()
	over := proto.Size(request) - connectapi.MaxMessageBytes
	last.JsonBody = []byte(body[:len(body)-len(`"}`)-over] + `"}`)
	if size := proto.Size(request); size != connectapi.MaxMessageBytes {
		t.Fatalf("encoded request has %d bytes, want %d", size, connectapi.MaxMessageBytes)
	}
	if _, err := client.Apply(t.Context(), connect.NewRequest(request)); err != nil {
		t.Fatal(err)
	}
	last.JsonBody = append(last.JsonBody, ' ')
	_, err := client.Apply(t.Context(), connect.NewRequest(request))
	requireCode(t, err, connect.CodeResourceExhausted)
}

func TestApplyReportsUnknownCommit(t *testing.T) {
	client := testClient(unknownCommitStore{})
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "doc"}
	_, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{putIfAbsent(key, `{}`)}}))
	connectErr, ok := err.(*connect.Error)
	if !ok || connectErr.Code() != connect.CodeUnavailable {
		t.Fatalf("got %v, want an unavailable Connect error", err)
	}
	if len(connectErr.Details()) != 1 {
		t.Fatalf("got %d details, want one", len(connectErr.Details()))
	}
	detail, err := connectErr.Details()[0].Value()
	if _, ok := detail.(*flashlightv1.CommitOutcomeUnknown); err != nil || !ok {
		t.Fatalf("got detail %v and error %v, want CommitOutcomeUnknown", detail, err)
	}
}

type unknownCommitStore struct{ document.Store }

func (unknownCommitStore) Apply(context.Context, []document.Operation) ([]document.Revision, error) {
	return nil, document.ErrUnknownCommit
}

func newTestStore(t *testing.T) *tarpstore.Store {
	t.Helper()
	return initializeTestStore(t, filepath.Join(t.TempDir(), "db"))
}

func initializeTestStore(t *testing.T, dir string) *tarpstore.Store {
	t.Helper()
	if err := (tarpstore.Options{}).Initialize(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	return openTestStore(t, dir)
}

func openTestStore(t *testing.T, dir string) *tarpstore.Store {
	t.Helper()
	store, err := (tarpstore.Options{}).OpenExistingWithObserver(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store
}

func testClient(store document.Store, options ...connect.ClientOption) flashlightv1connect.DocumentServiceClient {
	path, handler := connectapi.NewHandler(document.NewService(store))
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	client := &http.Client{Transport: handlerTransport{handler: mux}}
	return flashlightv1connect.NewDocumentServiceClient(client, "http://flashlight.test", options...)
}

type handlerTransport struct {
	handler http.Handler
}

func (transport handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func apply(t *testing.T, client flashlightv1connect.DocumentServiceClient, operations ...*flashlightv1.Operation) [][]byte {
	t.Helper()
	response, err := client.Apply(t.Context(), connect.NewRequest(&flashlightv1.ApplyRequest{Operations: operations}))
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg.Revisions
}

func putIfAbsent(key *flashlightv1.DocumentKey, body string) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_Put{
			Put: &flashlightv1.Put{JsonBody: []byte(body), Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}}},
		},
	}
}

func putIfRevisionMatches(key *flashlightv1.DocumentKey, expected []byte, body string) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_Put{
			Put: &flashlightv1.Put{JsonBody: []byte(body), Condition: &flashlightv1.Put_ExpectedRevision{ExpectedRevision: expected}},
		},
	}
}

func deleteOperation(key *flashlightv1.DocumentKey, expected []byte) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_Delete{
			Delete: &flashlightv1.Delete{ExpectedRevision: expected},
		},
	}
}

func checkRevision(key *flashlightv1.DocumentKey, expected []byte) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_CheckRevision{
			CheckRevision: &flashlightv1.CheckRevision{ExpectedRevision: expected},
		},
	}
}

func requireCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if got := connect.CodeOf(err); got != want {
		t.Fatalf("got %v, want %v (error %v)", got, want, err)
	}
}
