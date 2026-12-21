package sdk_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestSingleOperationMethodsUseApply(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "example"}
	wireKey := &pb.DocumentKey{Collection: "items", Id: "example"}
	body := activeBody(true)
	wirePut := &pb.Put{Body: body}
	updated := testTime(1)
	stale := testTime(0)
	requests := make(chan *pb.ApplyRequest, 3)
	path, handler := pbconnect.NewDocumentServiceHandler(applyServer{
		apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			select {
			case requests <- req:
			default:
				return nil, connect.NewError(connect.CodeResourceExhausted, nil)
			}
			operations := req.GetBatch()
			if len(operations) != 1 {
				return nil, connect.NewError(connect.CodeInvalidArgument, nil)
			}
			if operations[0].GetPut() != nil {
				return &pb.ApplyResponse{UpdateTime: timestamppb.New(updated)}, nil
			}
			if !proto.Equal(operations[0].GetCurrentDocument(), wireUpdatedAt(updated)) {
				return nil, connect.NewError(connect.CodeAborted, nil)
			}
			return &pb.ApplyResponse{}, nil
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
	client := sdk.NewClient(server.Client(), server.URL).Namespace("test")

	got, err := client.Put(t.Context(), key, `{"active":true}`, sdk.Exists(false))
	if err != nil || !got.Equal(updated) {
		t.Fatalf("Put returned %v, %v, want %v", got, err, updated)
	}
	if err := client.Delete(t.Context(), key, sdk.UpdatedAt(stale)); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("Delete with a stale update time returned %v, want aborted", err)
	}
	if err := client.Delete(t.Context(), key, sdk.UpdatedAt(got)); err != nil {
		t.Fatal(err)
	}
	want := []*pb.Operation{
		{Key: wireKey, CurrentDocument: wireExists(false), Change: &pb.Operation_Put{Put: wirePut}},
		{Key: wireKey, CurrentDocument: wireUpdatedAt(stale), Change: &pb.Operation_Delete{Delete: &pb.Delete{}}},
		{Key: wireKey, CurrentDocument: wireUpdatedAt(updated), Change: &pb.Operation_Delete{Delete: &pb.Delete{}}},
	}
	for i, op := range want {
		select {
		case request := <-requests:
			if !proto.Equal(request, &pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{op}}) {
				t.Errorf("request %d = %v, want one operation %v", i, request, op)
			}
		default:
			t.Fatalf("missing Apply request %d", i)
		}
	}
}

func TestApplySendsUpdateTimeCheckWithMutations(t *testing.T) {
	body := activeBody(true)
	wirePut := &pb.Put{Body: body}
	receiptBody := &sdk.MapValue{Fields: map[string]*sdk.Value{
		"issued": {Kind: &sdk.Value_TimestampValue{TimestampValue: timestamppb.New(testTime(1))}},
	}}
	operations := []*pb.Operation{
		{
			Key:             &pb.DocumentKey{Collection: "tokens", Id: "new"},
			CurrentDocument: wireExists(false),
			Change:          &pb.Operation_Put{Put: wirePut},
		},
		{
			Key:             &pb.DocumentKey{Collection: "accounts", Id: "active"},
			CurrentDocument: wireUpdatedAt(testTime(1)),
			Change:          &pb.Operation_Check{Check: &pb.Check{}},
		},
		{
			Key:             &pb.DocumentKey{Collection: "grants", Id: "one-time"},
			CurrentDocument: wireUpdatedAt(testTime(0)),
			Change:          &pb.Operation_Delete{Delete: &pb.Delete{}},
		},
		{
			Key:             &pb.DocumentKey{Collection: "receipts", Id: "exchange"},
			CurrentDocument: wireExists(false),
			Change:          &pb.Operation_Put{Put: &pb.Put{Body: receiptBody}},
		},
	}
	wantRequest := &pb.ApplyRequest{Namespace: "test", Batch: operations}
	wantResponse := &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(2))}
	path, handler := pbconnect.NewDocumentServiceHandler(applyServer{
		apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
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
	client := sdk.NewClient(server.Client(), server.URL).Namespace("test")

	put, err := sdk.PutOperation(sdk.Key{Collection: "tokens", ID: "new"}, `{"active":true}`, sdk.Exists(false))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Apply(t.Context(),
		put,
		sdk.CheckOperation(sdk.Key{Collection: "accounts", ID: "active"}, sdk.UpdatedAt(testTime(1))),
		sdk.DeleteOperation(sdk.Key{Collection: "grants", ID: "one-time"}, sdk.UpdatedAt(testTime(0))),
		sdk.TypedPutOperation(sdk.Key{Collection: "receipts", ID: "exchange"}, receiptBody, sdk.Exists(false)),
	)
	if err != nil || response == nil || !response.Equal(wantResponse.GetUpdateTime().AsTime()) {
		t.Fatalf("Apply response = %v, %v, want %v", response, err, wantResponse)
	}
}

func TestApplyDoesNotReplayAfterResponseLoss(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "example"}
	body := activeBody(true)
	updated := testTime(1)
	var stored atomic.Pointer[pb.Document]
	var attempts atomic.Int32
	path, handler := pbconnect.NewDocumentServiceHandler(applyServer{
		apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			attempts.Add(1)
			op := req.GetBatch()[0]
			doc := &pb.Document{Key: op.GetKey(), Fields: op.GetPut().GetBody().GetFields(), CreateTime: timestamppb.New(testTime(0)), UpdateTime: timestamppb.New(updated)}
			if !stored.CompareAndSwap(nil, doc) {
				return nil, connect.NewError(connect.CodeAlreadyExists, nil)
			}
			return &pb.ApplyResponse{UpdateTime: timestamppb.New(updated)}, nil
		},
		get: func(*pb.GetRequest) *pb.Document { return stored.Load() },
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
	})}, server.URL).Namespace("test")
	put, err := sdk.PutOperation(key, `{"active":true}`, sdk.Exists(false))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Apply(t.Context(), put)
	if err == nil {
		t.Fatal("Apply acknowledged a lost response")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("server received %d Apply requests, want one", got)
	}
	client = sdk.NewClient(server.Client(), server.URL).Namespace("test")
	doc, err := client.Get(t.Context(), key)
	if err != nil || doc.Key != key || !proto.Equal(&pb.MapValue{Fields: doc.Fields}, body) || !doc.UpdateTime.Equal(updated) || !doc.CreateTime.Equal(testTime(0)) {
		t.Fatalf("Get after reconnect = %v, %v", doc, err)
	}
}

type applyServer struct {
	pbconnect.UnimplementedDocumentServiceHandler
	apply func(*pb.ApplyRequest) (*pb.ApplyResponse, error)
	get   func(*pb.GetRequest) *pb.Document
}

func (s applyServer) Apply(_ context.Context, req *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error) {
	response, err := s.apply(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(response), nil
}

func (s applyServer) Get(_ context.Context, req *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error) {
	return connect.NewResponse(&pb.GetResponse{Document: s.get(req.Msg)}), nil
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func activeBody(active bool) *pb.MapValue {
	return &pb.MapValue{Fields: map[string]*pb.Value{
		"active": {Kind: &pb.Value_BooleanValue{BooleanValue: active}},
	}}
}

func TestSDKChecksWritesAndReturnedUpdateTime(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "example"}
	body := activeBody(true)
	expected := testTime(1)
	var requests atomic.Int32
	_, handler := pbconnect.NewDocumentServiceHandler(applyServer{
		apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			requests.Add(1)
			op := req.GetBatch()[0]
			if !proto.Equal(op.GetCurrentDocument(), wireUpdatedAt(expected)) || !proto.Equal(op.GetPut().GetBody(), body) {
				t.Errorf("replacement = %v, want update time %v and body %v", op, expected, body)
			}
			return &pb.ApplyResponse{UpdateTime: timestamppb.New(expected.Add(time.Nanosecond))}, nil
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL).Namespace("test")

	if _, err := client.Apply(t.Context(), sdk.TypedPutOperation(key, nil, nil)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("typed Put with a missing body returned %v, want invalid argument", err)
	}
	if _, err := client.Apply(t.Context(), sdk.Operation{}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("Apply with a missing operation returned %v, want invalid argument", err)
	}
	if _, err := client.Apply(t.Context(), sdk.CheckOperation(key, nil)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("Apply with a missing check precondition returned %v, want invalid argument", err)
	}
	if _, err := client.Put(t.Context(), key, `{"active":true}`, sdk.UpdatedAt(expected.Add(time.Nanosecond))); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("Put with a non-microsecond precondition returned %v, want invalid argument", err)
	}
	if _, err := client.Put(t.Context(), key, `{"active":true}`, sdk.UpdatedAt(expected)); err == nil {
		t.Fatal("Put accepted a non-microsecond returned update time")
	}
	if count := requests.Load(); count != 1 {
		t.Fatalf("server received %d calls, want the single valid replacement", count)
	}
}

func TestApplyValidatesUpdateTimePresence(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "example"}
	guard := sdk.Key{Collection: "items", ID: "guard"}
	put := sdk.TypedPutOperation(key, activeBody(true), nil)
	noPuts := []sdk.Operation{sdk.DeleteOperation(key, nil), sdk.CheckOperation(guard, sdk.Exists(true))}
	for _, test := range []struct {
		name       string
		operations []sdk.Operation
		response   *pb.ApplyResponse
		wantError  bool
	}{
		{name: "missing for put", operations: []sdk.Operation{put}, response: &pb.ApplyResponse{}, wantError: true},
		{name: "unexpected without put", operations: noPuts, response: &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(0))}, wantError: true},
		{name: "absent without put", operations: noPuts, response: &pb.ApplyResponse{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, handler := pbconnect.NewDocumentServiceHandler(applyServer{
				apply: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
					return test.response, nil
				},
			})
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := sdk.NewClient(server.Client(), server.URL, connect.WithProtoJSON()).Namespace("test")
			updated, err := client.Apply(t.Context(), test.operations...)
			if updated != nil || (err != nil) != test.wantError {
				t.Fatalf("Apply = %v, %v, want no update time and error=%t", updated, err, test.wantError)
			}
		})
	}
}

func TestJSONWritesRejectInvalidObjectsBeforeRPC(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "example"}
	mask := sdk.DocumentMask{"active"}
	var requests atomic.Int32
	client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("unexpected RPC for an invalid JSON object")
	})}, "http://example.invalid").Namespace("test")

	for _, body := range []string{
		"", "{", "[]", "null", "{} {}", `{"active":true,"active":false}`,
		`{"nested":[{"\ud800":true}]}`, `{"value":"\udc00"}`,
	} {
		if _, err := client.Put(t.Context(), key, body, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("Put with %q returned %v, want invalid argument", body, err)
		}
		if _, err := client.Patch(t.Context(), key, body, mask, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("Patch with %q returned %v, want invalid argument", body, err)
		}
		if _, err := sdk.PutOperation(key, body, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("PutOperation with %q returned %v, want invalid argument", body, err)
		}
		if _, err := sdk.PatchOperation(key, body, mask, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("PatchOperation with %q returned %v, want invalid argument", body, err)
		}
	}
	if count := requests.Load(); count != 0 {
		t.Fatalf("invalid JSON caused %d RPCs", count)
	}
}

func testTime(micros int) time.Time {
	return time.Date(2026, 11, 30, 1, 2, 3, micros*1000, time.UTC)
}

func wireExists(exists bool) *pb.Precondition {
	return &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: exists}}
}

func wireUpdatedAt(at time.Time) *pb.Precondition {
	return &pb.Precondition{ConditionType: &pb.Precondition_UpdateTime{UpdateTime: timestamppb.New(at)}}
}

func TestNamespaceHandlesShareTransport(t *testing.T) {
	_, handler := pbconnect.NewDocumentServiceHandler(applyServer{apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
		if req.Namespace != req.Batch[0].Key.Id {
			t.Errorf("wrong namespace: %v", req)
		}
		return &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(1))}, nil
	}})
	client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	})}, "http://flashlight.test")
	blog, sns := client.Namespace("blog"), client.Namespace("sns")
	for name, db := range map[sdk.ID]*sdk.Namespace{"blog": blog, "sns": sns} {
		if _, err := db.Put(t.Context(), sdk.Key{Collection: "users", ID: name}, "{}", nil); err != nil {
			t.Fatal(err)
		}
	}
}
