package direct_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func clients(t *testing.T, space hitchstore.Keyspace) (*direct.Runtime, *sdk.Namespace, *sdk.Namespace) {
	t.Helper()
	cfg := direct.Config{Namespaces: []hitchstore.Keyspace{space}, Callers: map[string]string{"reader": "", "watcher": "audit"}}
	rt, err := direct.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	cfg.Callers["reader"] = "forged"
	cfg.Callers["intruder"] = "audit"
	client, err := rt.NewClient("reader")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(rt.Handler(func(context.Context) string { return "reader" }))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return rt, client.Namespace("test"), sdk.NewClient(srv.Client(), srv.URL).Namespace("test")
}

func initialized(t *testing.T) *hitchtest.Space {
	t.Helper()
	s := hitchtest.New()
	err := hitchstore.Initialize(t.Context(), s, []document.IndexDefinition{{
		Collection: "orders", Name: "by_status", Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func requireCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

func TestClientParity(t *testing.T) {
	space := initialized(t)
	_, local, remote := clients(t, space)
	ctx := t.Context()
	checkRouteParity(t, func(id, route, op string) error {
		db := map[string]*sdk.Namespace{"direct": local, "remote": remote}[route]
		key := sdk.Key{Collection: "orders", ID: sdk.ID(id)}
		switch op {
		case "write":
			_, err := db.Put(ctx, key, `{"status":"new"}`, nil)
			return err
		case "invalid":
			put, err := sdk.PutOperation(key, `{"status":"wrong"}`, nil)
			if err != nil {
				t.Fatal(err)
			}
			// A duplicate key must reject the entire batch before storage.
			attempts := space.Attempts()
			_, err = db.Apply(ctx, put, sdk.DeleteOperation(key, nil))
			if attempts != space.Attempts() {
				t.Fatal("invalid batch submitted")
			}
			return err
		default:
			doc, err := db.Get(ctx, key)
			if err == nil && doc.Fields["status"].GetStringValue() != "new" {
				t.Fatal("wrong value", doc)
			}
			return err
		}
	})
}

func TestRouteOperationsAndContention(t *testing.T) {
	_, local, remote := clients(t, initialized(t))
	for _, p := range []struct {
		id       string
		db, peer *sdk.Namespace
	}{{"direct", local, remote}, {"remote", remote, local}} {
		t.Run(p.id, func(t *testing.T) {
			ctx := t.Context()
			key := sdk.Key{Collection: "orders", ID: sdk.ID(p.id)}
			n := 0
			_, err := p.db.RunTransaction(ctx, []sdk.Key{key}, func(ctx context.Context, seen []sdk.BatchGetResult) ([]sdk.Operation, error) {
				n++
				if n == 1 {
					if _, err := p.peer.Put(ctx, key, `{"status":"taken"}`, nil); err != nil {
						return nil, err
					}
				} else if seen[0].Document.Fields["status"].GetStringValue() != "taken" {
					t.Fatal("stale retry")
				}
				put, err := sdk.PutOperation(key, `{"status":"ready","other":1}`, nil)
				return []sdk.Operation{put}, err
			})
			if err != nil || n != 2 {
				t.Fatalf("guard retry count %d, %v", n, err)
			}
			rows, err := p.db.BatchGet(ctx, []sdk.Key{key, key}, sdk.DocumentMask{"status"})
			if err != nil || len(rows) != 2 || len(rows[0].Document.Fields) != 1 {
				t.Fatal(rows, err)
			}
			delete(rows[0].Document.Fields, "status")
			if rows[1].Document.Fields["status"].GetStringValue() != "ready" {
				t.Fatal("duplicate slots alias")
			}
			page, err := p.db.List(ctx, "orders", 1, "")
			// The previous run can leave a tombstone before this key.
			if err == nil && len(page.Documents) == 0 && page.NextPageToken != "" {
				page, err = p.db.List(ctx, "orders", 1, page.NextPageToken)
			}
			if err != nil || len(page.Documents) != 1 {
				t.Fatal(page, err)
			}
			tuple := []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "ready"}}}
			page, err = p.db.Query(ctx, sdk.Query{Collection: "orders", Index: "by_status", EqualPrefix: tuple})
			if err != nil || len(page.Documents) != 1 || page.Documents[0].Key != key {
				t.Fatal(page, err)
			}
			_, err = p.db.Count(ctx, "orders", "by_status", tuple)
			requireCode(t, err, connect.CodeFailedPrecondition)
			if err := p.peer.Delete(ctx, key, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCallerAndShutdown(t *testing.T) {
	space := initialized(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	rt, local, remote := clients(t, space)
	_, err := rt.NewClient("intruder")
	requireCode(t, err, connect.CodePermissionDenied)
	for _, db := range []*sdk.Namespace{local, remote} {
		sub := sdk.Subscription{Consumer: "one"}
		s, err := db.WatchChanges(ctx, sub)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Receive()
		requireCode(t, err, connect.CodePermissionDenied)
		s.Close()
		_, err = db.AckChanges(ctx, sub, make([]byte, 32))
		requireCode(t, err, connect.CodePermissionDenied)
	}
	watcher, err := rt.NewClient("watcher")
	if err != nil {
		t.Fatal(err)
	}
	// A bound caller reaches the domain check, but this namespace has no feed.
	_, err = watcher.Namespace("test").AckChanges(ctx, sdk.Subscription{Consumer: "one"}, make([]byte, 32))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, deny := rt.Handler(nil)
	srv := httptest.NewServer(deny)
	defer srv.Close()
	db := sdk.NewClient(srv.Client(), srv.URL).Namespace("test")
	attempts := space.Attempts()
	key := sdk.Key{Collection: "orders", ID: "rejected"}
	_, err = db.Put(ctx, key, `{}`, nil)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = local.Put(ctx, key, `{"large":"`+strings.Repeat("a", direct.MaxMessageBytes)+`"}`, nil)
	requireCode(t, err, connect.CodeResourceExhausted)
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	if rt.Ready(ctx) {
		t.Fatal("closed runtime ready")
	}
	_, err = rt.NewClient("reader")
	requireCode(t, err, connect.CodeFailedPrecondition)
	for _, client := range []*sdk.Namespace{local, remote} {
		_, err = client.Put(ctx, key, `{}`, nil)
		requireCode(t, err, connect.CodeFailedPrecondition)
	}
	if attempts != space.Attempts() {
		t.Fatal("rejected request changed storage")
	}
}

type lostReply struct{ *hitchtest.Space }

func (s lostReply) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	if _, err := s.Space.Apply(ctx, req); err != nil {
		return nil, err
	}
	return nil, hitch.ErrUnknownCommit
}

func TestNoFallbackAfterLostReply(t *testing.T) {
	space := lostReply{initialized(t)}
	_, local, remote := clients(t, space)
	for i, db := range []*sdk.Namespace{local, remote} {
		key := sdk.Key{Collection: "orders", ID: []sdk.ID{"first", "second"}[i]}
		before := space.Attempts()
		_, err := db.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
			op, err := sdk.PutOperation(key, `{"status":"lost"}`, nil)
			return []sdk.Operation{op}, err
		})
		requireCode(t, err, connect.CodeUnavailable)
		var rpc *connect.Error
		if !errors.As(err, &rpc) || len(rpc.Details()) != 1 || rpc.Details()[0].Type() != "flashlight.v1.CommitOutcomeUnknown" || space.Attempts() != before+1 {
			t.Fatal("unknown outcome replayed or hidden", err)
		}
		doc, err := db.Get(t.Context(), key)
		if err != nil || doc.Fields["status"].GetStringValue() != "lost" {
			t.Fatal(doc, err)
		}
	}
}

func TestOpenRejectsInvalidBindings(t *testing.T) {
	s := initialized(t)
	for _, c := range []direct.Config{
		{}, {Namespaces: []hitchstore.Keyspace{s}, Callers: map[string]string{"a": document.ProjectionGroup}},
		{Namespaces: []hitchstore.Keyspace{s}, Callers: map[string]string{"": "x"}},
		{Namespaces: []hitchstore.Keyspace{s, s}, Callers: map[string]string{"a": ""}},
		{Namespaces: []hitchstore.Keyspace{hitchtest.New()}, Callers: map[string]string{"a": ""}},
	} {
		if _, err := direct.Open(t.Context(), c); err == nil {
			t.Fatal("invalid runtime accepted")
		}
	}
}

type slowSpace struct {
	*hitchtest.Space
	began chan struct{}
}

func (s slowSpace) Get(ctx context.Context, req *hitch.GetRequest) (*hitch.GetResponse, error) {
	if len(req.GetKey()) == 2 {
		return s.Space.Get(ctx, req)
	} // manifest
	close(s.began)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCloseInterruptsRead(t *testing.T) {
	s := slowSpace{initialized(t), make(chan struct{})}
	rt, client, _ := clients(t, s)
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := client.Get(ctx, sdk.Key{Collection: "orders", ID: "slow"})
		done <- err
	}()
	select {
	case <-s.began:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		requireCode(t, err, connect.CodeCanceled)
	case <-ctx.Done():
		t.Fatal("read not canceled")
	}
}

func TestMalformedGoValues(t *testing.T) {
	space := initialized(t)
	_, local, remote := clients(t, space)
	attempts := space.Attempts()
	for _, db := range []*sdk.Namespace{local, remote} {
		var nilScalar *sdk.Scalar_StringValue
		bad := &sdk.Scalar{Value: nilScalar}
		_, err := db.Query(t.Context(), sdk.Query{Collection: "orders", Index: "by_status", EqualPrefix: []*sdk.Scalar{bad}})
		requireCode(t, err, connect.CodeInvalidArgument)
		_, err = db.Query(t.Context(), sdk.Query{Collection: "orders", Index: "by_status", NextRange: &sdk.Range{Upper: bad}})
		requireCode(t, err, connect.CodeInvalidArgument)
		_, err = db.Count(t.Context(), "orders", "by_status", []*sdk.Scalar{bad})
		requireCode(t, err, connect.CodeInvalidArgument)
		var nilValue *sdk.Value_StringValue
		body := &sdk.MapValue{Fields: map[string]*sdk.Value{"status": {Kind: nilValue}}}
		key := sdk.Key{Collection: "orders", ID: "invalid"}
		_, err = db.Apply(t.Context(), sdk.TypedPutOperation(key, body, nil))
		requireCode(t, err, connect.CodeInvalidArgument)
		body.Fields["status"] = &sdk.Value{Kind: &sdk.Value_MapValue{MapValue: body}}
		_, err = db.Apply(t.Context(), sdk.TypedPutOperation(key, body, nil))
		requireCode(t, err, connect.CodeResourceExhausted)
	}
	if attempts != space.Attempts() {
		t.Fatal("malformed value reached storage")
	}
}

func TestCanceledBeforeCall(t *testing.T) {
	_, local, remote := clients(t, initialized(t))
	for _, expired := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		cause, code := context.Canceled, connect.CodeCanceled
		if expired {
			ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
			defer cancel()
			cause, code = context.DeadlineExceeded, connect.CodeDeadlineExceeded
		}
		for _, db := range []*sdk.Namespace{remote, local} {
			_, err := db.Get(ctx, sdk.Key{Collection: "orders", ID: "canceled"})
			if !errors.Is(err, cause) {
				t.Fatalf("expected %v, got %v", cause, err)
			}
			requireCode(t, err, code)
		}
	}
}

func TestNamespaceListHistory(t *testing.T) {
	ctx := t.Context()
	first := initialized(t)
	_, local, remote := clients(t, first)
	for _, id := range []sdk.ID{"a", "b"} {
		if _, err := local.Put(ctx, sdk.Key{Collection: "orders", ID: id}, `{"status":"ok"}`, nil); err != nil {
			t.Fatal(err)
		}
	}
	page, err := remote.List(ctx, "orders", 1, "")
	if err != nil || page.NextPageToken == "" {
		t.Fatal(page, err)
	}
	_, peer, _ := clients(t, first)
	if tail, err := peer.List(ctx, "orders", 1, page.NextPageToken); err != nil || len(tail.Documents) != 1 {
		t.Fatal(tail, err)
	}
	_, fresh, _ := clients(t, initialized(t))
	_, err = fresh.List(ctx, "orders", 1, page.NextPageToken)
	requireCode(t, err, connect.CodeInvalidArgument)
}
