package sdk_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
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

type applyServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	apply func(*flashlightv1.ApplyRequest) (*flashlightv1.ApplyResponse, error)
}

func (s applyServer) Apply(_ context.Context, req *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
	response, err := s.apply(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(response), nil
}
