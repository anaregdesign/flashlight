package sdk_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/proto"
)

func TestSingleOperationMethodsUseApply(t *testing.T) {
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "example"}
	put := &flashlightv1.Put{
		JsonBody:  []byte(`{"active":true}`),
		Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}},
	}
	revision := []byte("0123456789abcdef")
	stale := []byte("fedcba9876543210")
	requests := make(chan *flashlightv1.ApplyRequest, 3)
	path, handler := flashlightv1connect.NewDocumentServiceHandler(applyServer{
		apply: func(req *flashlightv1.ApplyRequest) (*flashlightv1.ApplyResponse, error) {
			select {
			case requests <- req:
			default:
				return nil, connect.NewError(connect.CodeResourceExhausted, nil)
			}
			operations := req.GetOperations()
			if len(operations) != 1 {
				return nil, connect.NewError(connect.CodeInvalidArgument, nil)
			}
			if operations[0].GetPut() != nil {
				return &flashlightv1.ApplyResponse{Revisions: [][]byte{revision}}, nil
			}
			if !bytes.Equal(operations[0].GetDelete().GetExpectedRevision(), revision) {
				return nil, connect.NewError(connect.CodeAborted, nil)
			}
			return &flashlightv1.ApplyResponse{}, nil
		},
	})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType := r.Header.Get("Content-Type"); contentType != "application/proto" {
			t.Errorf("Content-Type = %q, want application/proto", contentType)
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)

	got, err := client.Put(t.Context(), key.Collection, key.Id, put)
	if err != nil || !bytes.Equal(got, revision) {
		t.Fatalf("Put returned %x, %v, want %x", got, err, revision)
	}
	if err := client.Delete(t.Context(), key.Collection, key.Id, stale); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("Delete with a stale revision returned %v, want aborted", err)
	}
	if err := client.Delete(t.Context(), key.Collection, key.Id, got); err != nil {
		t.Fatal(err)
	}
	want := []*flashlightv1.Operation{
		{Key: key, Change: &flashlightv1.Operation_Put{Put: put}},
		{Key: key, Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{ExpectedRevision: stale}}},
		{Key: key, Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{ExpectedRevision: revision}}},
	}
	for i, op := range want {
		select {
		case request := <-requests:
			if !proto.Equal(request, &flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{op}}) {
				t.Errorf("request %d = %v, want one operation %v", i, request, op)
			}
		default:
			t.Fatalf("missing Apply request %d", i)
		}
	}
}

func TestApplySendsRevisionCheckWithMutations(t *testing.T) {
	put := &flashlightv1.Put{
		JsonBody:  []byte(`{"active":true}`),
		Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}},
	}
	operations := []*flashlightv1.Operation{
		{
			Key:    &flashlightv1.DocumentKey{Collection: "tokens", Id: "new"},
			Change: &flashlightv1.Operation_Put{Put: put},
		},
		{
			Key: &flashlightv1.DocumentKey{Collection: "accounts", Id: "active"},
			Change: &flashlightv1.Operation_CheckRevision{CheckRevision: &flashlightv1.CheckRevision{
				ExpectedRevision: []byte("0123456789abcdef"),
			}},
		},
		{
			Key: &flashlightv1.DocumentKey{Collection: "grants", Id: "one-time"},
			Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{
				ExpectedRevision: []byte("fedcba9876543210"),
			}},
		},
		{
			Key:    &flashlightv1.DocumentKey{Collection: "receipts", Id: "exchange"},
			Change: &flashlightv1.Operation_Put{Put: put},
		},
	}
	wantRequest := &flashlightv1.ApplyRequest{Operations: operations}
	wantResponse := &flashlightv1.ApplyResponse{
		Revisions: [][]byte{[]byte("token-revision01"), []byte("receipt-revis001")},
	}
	path, handler := flashlightv1connect.NewDocumentServiceHandler(applyServer{
		apply: func(req *flashlightv1.ApplyRequest) (*flashlightv1.ApplyResponse, error) {
			if !proto.Equal(req, wantRequest) {
				t.Errorf("Apply request = %v, want %v", req, wantRequest)
			}
			return wantResponse, nil
		},
	})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)

	response, err := client.Apply(t.Context(), operations...)
	if err != nil || !proto.Equal(response, wantResponse) {
		t.Fatalf("Apply response = %v, %v, want %v", response, err, wantResponse)
	}
}

func TestApplyDoesNotReplayAfterResponseLoss(t *testing.T) {
	key := &flashlightv1.DocumentKey{Collection: "items", Id: "example"}
	body := []byte(`{"active":true}`)
	revision := []byte("0123456789abcdef")
	var stored atomic.Pointer[flashlightv1.Document]
	var attempts atomic.Int32
	path, handler := flashlightv1connect.NewDocumentServiceHandler(applyServer{
		apply: func(req *flashlightv1.ApplyRequest) (*flashlightv1.ApplyResponse, error) {
			attempts.Add(1)
			op := req.GetOperations()[0]
			doc := &flashlightv1.Document{Key: op.GetKey(), JsonBody: op.GetPut().GetJsonBody(), Revision: revision}
			if !stored.CompareAndSwap(nil, doc) {
				return nil, connect.NewError(connect.CodeAlreadyExists, nil)
			}
			return &flashlightv1.ApplyResponse{Revisions: [][]byte{revision}}, nil
		},
		get: func(*flashlightv1.GetRequest) *flashlightv1.Document { return stored.Load() },
	})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		response, err := server.Client().Transport.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if _, err := io.Copy(io.Discard, response.Body); err != nil {
			return nil, err
		}
		return nil, io.ErrUnexpectedEOF
	})}, server.URL)
	_, err := client.Apply(t.Context(), &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
			JsonBody:  body,
			Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}},
		}},
	})
	if err == nil {
		t.Fatal("Apply acknowledged a lost response")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("server received %d Apply requests, want one", got)
	}
	client = sdk.NewClient(server.Client(), server.URL)
	doc, err := client.Get(t.Context(), key.GetCollection(), key.GetId())
	if err != nil || !bytes.Equal(doc.GetJsonBody(), body) || !bytes.Equal(doc.GetRevision(), revision) {
		t.Fatalf("Get after reconnect = %v, %v", doc, err)
	}
}

type applyServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	apply func(*flashlightv1.ApplyRequest) (*flashlightv1.ApplyResponse, error)
	get   func(*flashlightv1.GetRequest) *flashlightv1.Document
}

func (s applyServer) Apply(_ context.Context, req *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
	response, err := s.apply(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(response), nil
}

func (s applyServer) Get(_ context.Context, req *connect.Request[flashlightv1.GetRequest]) (*connect.Response[flashlightv1.GetResponse], error) {
	return connect.NewResponse(&flashlightv1.GetResponse{Document: s.get(req.Msg)}), nil
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
