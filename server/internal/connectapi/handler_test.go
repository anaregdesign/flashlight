package connectapi_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestConditionalWriteAndReopen(t *testing.T) {
	dir := t.TempDir()
	store := openTestStore(t, dir)
	client := testClient(store)
	ctx := t.Context()
	body := " { \"number\": 90071992547409931234567890 } "
	account := &flashlightv1.DocumentKey{Collection: "accounts", Id: "account"}
	session := &flashlightv1.DocumentKey{Collection: "sessions", Id: "session"}
	created := write(t, client, create(account, body))
	accountDoc, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: account}))
	if err != nil || string(accountDoc.Msg.Document.JsonBody) != body {
		t.Fatalf("Get did not preserve the original JSON: %v, %v", accountDoc, err)
	}
	if !bytes.Equal(created[0], accountDoc.Msg.Document.Revision) {
		t.Fatal("Get and Write returned different revisions")
	}

	stale := bytes.Clone(created[0])
	stale[0] ^= 1
	_, err = client.Write(ctx, connect.NewRequest(&flashlightv1.WriteRequest{Operations: []*flashlightv1.WriteOperation{
		create(session, "{}"), replace(account, stale, "{}"),
	}}))
	requireCode(t, err, connect.CodeAborted)
	_, err = client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: session}))
	requireCode(t, err, connect.CodeNotFound)

	revisions := write(t, client, create(session, "{}"), replace(account, created[0], "{\"active\":true}"))
	if len(revisions) != 2 {
		t.Fatalf("got %d revisions, want 2", len(revisions))
	}
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			_, err := client.Write(ctx, connect.NewRequest(&flashlightv1.WriteRequest{
				Operations: []*flashlightv1.WriteOperation{replace(session, revisions[0], "{\"used\":true}")},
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
	write(t, client, &flashlightv1.WriteOperation{
		Key: account,
		Change: &flashlightv1.WriteOperation_Delete{
			Delete: &flashlightv1.DeleteDocument{ExpectedRevision: revisions[1]},
		},
	})
	recreated := write(t, client, create(account, "{}"))
	if bytes.Equal(recreated[0], revisions[1]) {
		t.Fatal("recreated key reused an old revision")
	}
}

func TestListCursorAndResponseLimit(t *testing.T) {
	store := openTestStore(t, t.TempDir())
	client := testClient(store)
	ctx := t.Context()
	for _, id := range []string{"z", "a-", "a"} {
		write(t, client, create(&flashlightv1.DocumentKey{Collection: "items", Id: id}, "{}"))
	}
	write(t, client, create(&flashlightv1.DocumentKey{Collection: "items2", Id: "a"}, "{}"))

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

	large := `{"payload":"` + strings.Repeat("x", 245<<10) + `"}`
	const count = 14
	operations := make([]*flashlightv1.WriteOperation, count)
	for i := range operations {
		key := &flashlightv1.DocumentKey{Collection: "large", Id: fmt.Sprintf("%02d", i)}
		operations[i] = create(key, large)
	}
	write(t, client, operations...)
	jsonClient := testClient(store, connect.WithProtoJSON())
	first, err := jsonClient.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{Collection: "large"}))
	if err != nil || len(first.Msg.Documents) == 0 || len(first.Msg.Documents) >= count || first.Msg.NextPageToken == "" {
		t.Fatalf("expected a partial JSON page with a continuation, got error %v", err)
	}
	second, err := jsonClient.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{
		Collection: "large", PageToken: first.Msg.NextPageToken,
	}))
	if err != nil || len(first.Msg.Documents)+len(second.Msg.Documents) != count || second.Msg.NextPageToken != "" {
		t.Fatalf("expected the final JSON page, got error %v", err)
	}
}

func TestWriteRejectsInvalidJSONObjects(t *testing.T) {
	client := testClient(openTestStore(t, t.TempDir()))
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "doc"}
	for _, body := range []string{`{"nested":[{"duplicate":1,"duplicate":2}]}`, `{} {}`, `[]`} {
		_, err := client.Write(t.Context(), connect.NewRequest(&flashlightv1.WriteRequest{
			Operations: []*flashlightv1.WriteOperation{create(key, body)},
		}))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	_, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
	requireCode(t, err, connect.CodeNotFound)
}

func openTestStore(t *testing.T, dir string) *tarpstore.Store {
	t.Helper()
	store, err := tarpstore.Open(t.Context(), dir)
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

func testClient(store *tarpstore.Store, options ...connect.ClientOption) flashlightv1connect.DocumentServiceClient {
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

func write(t *testing.T, client flashlightv1connect.DocumentServiceClient, operations ...*flashlightv1.WriteOperation) [][]byte {
	t.Helper()
	response, err := client.Write(t.Context(), connect.NewRequest(&flashlightv1.WriteRequest{Operations: operations}))
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg.Revisions
}

func create(key *flashlightv1.DocumentKey, body string) *flashlightv1.WriteOperation {
	return &flashlightv1.WriteOperation{
		Key: key,
		Change: &flashlightv1.WriteOperation_Create{
			Create: &flashlightv1.CreateDocument{JsonBody: []byte(body)},
		},
	}
}

func replace(key *flashlightv1.DocumentKey, expected []byte, body string) *flashlightv1.WriteOperation {
	return &flashlightv1.WriteOperation{
		Key: key,
		Change: &flashlightv1.WriteOperation_Replace{
			Replace: &flashlightv1.ReplaceDocument{ExpectedRevision: expected, JsonBody: []byte(body)},
		},
	}
}

func requireCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if got := connect.CodeOf(err); got != want {
		t.Fatalf("got %v, want %v (error %v)", got, want, err)
	}
}
