package sdk_test

import (
	"context"
	"errors"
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

func TestRunTransactionRereadsAndGuardsEveryKey(t *testing.T) {
	keys := []sdk.Key{{Collection: "items", ID: "patch"}, {Collection: "elsewhere", ID: "create"},
		{Collection: "items", ID: "read"}, {Collection: "items", ID: "absent"}, {Collection: "items", ID: "delete"}}
	var reads, applies atomic.Int32
	body := activeBody(true)
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			attempt := reads.Add(1)
			if len(req.GetKeys()) != len(keys) || req.GetMask() != nil {
				t.Errorf("unexpected snapshot request: %v", req)
			}
			for i, key := range req.GetKeys() {
				if key.GetCollection() != string(keys[i].Collection) || key.GetId() != string(keys[i].ID) {
					t.Errorf("snapshot key %d = %v, want %v", i, key, keys[i])
				}
			}
			return transactionSnapshot(req, int(attempt), 1, 3), nil
		},
		write: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			attempt := applies.Add(1)
			guard := wireUpdatedAt(testTime(int(attempt)))
			want := &pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{
				{Key: wireKey(keys[1]), CurrentDocument: wireExists(false), Change: &pb.Operation_Put{Put: &pb.Put{Body: body}}},
				{Key: wireKey(keys[4]), CurrentDocument: guard, Change: &pb.Operation_Delete{Delete: &pb.Delete{}}},
				{Key: wireKey(keys[0]), CurrentDocument: guard, Change: &pb.Operation_Put{Put: &pb.Put{
					Body: body, UpdateMask: &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"active"}}}},
				}}},
				{Key: wireKey(keys[2]), CurrentDocument: guard, Change: &pb.Operation_Check{Check: &pb.Check{}}},
				{Key: wireKey(keys[3]), CurrentDocument: wireExists(false), Change: &pb.Operation_Check{Check: &pb.Check{}}},
			}}
			if !proto.Equal(req, want) {
				t.Errorf("guarded Apply %d = %v, want %v", attempt, req, want)
			}
			if attempt == 1 {
				return nil, connect.NewError(connect.CodeAborted, errors.New("read guard changed"))
			}
			return &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(10))}, nil
		},
	})

	calls := 0
	updated, err := client.RunTransaction(t.Context(), keys, func(_ context.Context, snapshot []sdk.BatchGetResult) ([]sdk.Operation, error) {
		calls++
		found, absent := snapshot[0], snapshot[1]
		if found.Key != keys[0] || absent.Key != keys[1] || found.Document == nil || absent.Document != nil ||
			!found.Document.UpdateTime.Equal(testTime(calls)) {
			t.Fatalf("callback %d received unexpected snapshot: %v", calls, snapshot)
		}
		snapshot[2].Document.UpdateTime = testTime(9) // Callback edits must not change the read guard.
		create, err := sdk.PutOperation(absent.Key, `{"active":true}`, sdk.Exists(false))
		if err != nil {
			return nil, err
		}
		patch, err := sdk.PatchOperation(found.Key, `{"active":true}`, sdk.DocumentMask{"active"}, sdk.Exists(true))
		if err != nil {
			return nil, err
		}
		return []sdk.Operation{
			create,
			sdk.DeleteOperation(snapshot[4].Key, sdk.UpdatedAt(snapshot[4].Document.UpdateTime)),
			patch,
		}, nil
	})
	if err != nil || calls != 2 || reads.Load() != 2 || applies.Load() != 2 || updated == nil || !updated.Equal(testTime(10)) {
		t.Fatalf("RunTransaction = %v, %v with reads=%d, applies=%d, callback calls=%d", updated, err, reads.Load(), applies.Load(), calls)
	}
}

func TestRunTransactionRetryDecisions(t *testing.T) {
	unknown, err := connect.NewErrorDetail(&pb.CommitOutcomeUnknown{})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name      string
		code      connect.Code
		detail    *connect.ErrorDetail
		wantCalls int
		clientErr bool
	}{
		{name: "conflict", code: connect.CodeAborted, wantCalls: 5},
		{name: "disappeared", code: connect.CodeNotFound, wantCalls: 5},
		{name: "appeared", code: connect.CodeAlreadyExists, wantCalls: 5},
		{name: "unknown commit", code: connect.CodeUnavailable, detail: unknown, wantCalls: 1},
		{name: "unknown detail", code: connect.CodeAborted, detail: unknown, wantCalls: 1},
		{name: "invalid operation", code: connect.CodeInvalidArgument, wantCalls: 1},
		{name: "client error", code: connect.CodeAborted, wantCalls: 1, clientErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			key := sdk.Key{Collection: "items", ID: "a"}
			var applies atomic.Int32
			implementation := transactionTestServer{
				read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
					return transactionSnapshot(req, 0), nil
				},
				write: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
					applies.Add(1)
					err := connect.NewError(test.code, errors.New("test Apply failure"))
					if test.detail != nil {
						err.AddDetail(test.detail)
					}
					return nil, err
				},
			}
			var options []connect.ClientOption
			if test.clientErr {
				options = append(options, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
					return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
						if req.Spec().Procedure == pbconnect.DocumentServiceApplyProcedure {
							applies.Add(1)
							return nil, connect.NewError(test.code, errors.New("client-side Apply error"))
						}
						return next(ctx, req)
					}
				})))
			}
			client := newTransactionTestClient(t, implementation, options...)
			callbacks := 0
			_, err := client.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
				callbacks++
				return []sdk.Operation{sdk.DeleteOperation(key, nil)}, nil
			})
			if connect.CodeOf(err) != test.code || callbacks != test.wantCalls || int(applies.Load()) != test.wantCalls {
				t.Fatalf("RunTransaction returned %v, callback=%d and Apply=%d, want status %v and %d calls",
					err, callbacks, applies.Load(), test.code, test.wantCalls)
			}
		})
	}
}

func TestRunTransactionValidatesReadOnlyObservations(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	callbackError := connect.NewError(connect.CodeAborted, errors.New("application decision"))
	var reads, applies atomic.Int32
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			return transactionSnapshot(req, int(reads.Add(1))), nil
		},
		write: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			attempt := int(applies.Add(1))
			want := &pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{{
				Key: wireKey(key), CurrentDocument: wireUpdatedAt(testTime(attempt)),
				Change: &pb.Operation_Check{Check: &pb.Check{}},
			}}}
			if !proto.Equal(req, want) {
				t.Errorf("read-only Apply = %v, want %v", req, want)
			}
			if attempt == 1 {
				return nil, connect.NewError(connect.CodeAborted, errors.New("observation changed"))
			}
			return &pb.ApplyResponse{}, nil
		},
	})
	for _, want := range []error{nil, callbackError} {
		updated, err := client.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
			return nil, want
		})
		if err != want || updated != nil {
			t.Fatalf("read-only transaction = %v, %v, want %v", updated, err, want)
		}
	}
	if reads.Load() != 3 || applies.Load() != 2 {
		t.Fatalf("expected a re-read after conflict and no Apply after a callback error, got reads=%d, Apply=%d", reads.Load(), applies.Load())
	}
}

func TestRunTransactionDeleteReturnsNoUpdateTime(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	var applies atomic.Int32
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			return transactionSnapshot(req, 1), nil
		},
		write: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			applies.Add(1)
			want := &pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{{
				Key:             wireKey(key),
				CurrentDocument: wireUpdatedAt(testTime(1)),
				Change:          &pb.Operation_Delete{Delete: &pb.Delete{}},
			}}}
			if !proto.Equal(req, want) {
				t.Errorf("guarded Apply = %v, want %v", req, want)
			}
			return &pb.ApplyResponse{}, nil
		},
	})
	updated, err := client.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
		return []sdk.Operation{sdk.DeleteOperation(key, nil)}, nil
	})
	if updated != nil || err != nil || applies.Load() != 1 {
		t.Fatalf("delete transaction = %v, %v with applies=%d, want nil timestamp and one Apply", updated, err, applies.Load())
	}
}

func TestRunTransactionRejectsInvalidKeysAndWrites(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	other := sdk.Key{Collection: "items", ID: "b"}
	var reads, applies atomic.Int32
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			reads.Add(1)
			return transactionSnapshot(req, 1), nil
		},
		write: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
			applies.Add(1)
			return nil, errors.New("unexpected Apply")
		},
	})
	callback := func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) { return nil, nil }
	for _, keys := range [][]sdk.Key{nil, {key, key}, make([]sdk.Key, 33)} {
		if _, err := client.RunTransaction(t.Context(), keys, callback); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("transaction accepted invalid declared keys %v: %v", keys, err)
		}
	}
	if _, err := client.RunTransaction(t.Context(), []sdk.Key{key}, nil); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("transaction accepted nil callback: %v", err)
	}
	if reads.Load() != 0 {
		t.Fatalf("invalid declared keys caused %d reads", reads.Load())
	}
	for _, writes := range [][]sdk.Operation{
		{sdk.DeleteOperation(other, nil)},
		{sdk.DeleteOperation(key, nil), sdk.DeleteOperation(key, nil)},
		{sdk.CheckOperation(key, sdk.Exists(true))},
		{sdk.DeleteOperation(key, sdk.Exists(false))},
		{sdk.DeleteOperation(key, sdk.UpdatedAt(testTime(0)))},
		{sdk.DeleteOperation(key, sdk.UpdatedAt(testTime(1).Add(time.Nanosecond)))},
		{{}},
	} {
		_, err := client.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
			return writes, nil
		})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("transaction accepted invalid callback writes: %v", err)
		}
	}
	if applies.Load() != 0 {
		t.Fatalf("invalid callback writes caused %d Applies", applies.Load())
	}
}

func TestRunTransactionDoesNotRetryLostCommitResponse(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	var reads, applies atomic.Int32
	server := newTransactionTestServer(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			reads.Add(1)
			return transactionSnapshot(req, 1), nil
		},
		write: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
			applies.Add(1)
			return &pb.ApplyResponse{}, nil
		},
	})
	client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		res, err := server.Client().Transport.RoundTrip(req)
		if err != nil || req.URL.Path != pbconnect.DocumentServiceApplyProcedure {
			return res, err
		}
		res.Body.Close()
		return nil, errors.New("lost response")
	})}, server.URL).Namespace("test")
	_, err := client.RunTransaction(t.Context(), []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
		return []sdk.Operation{sdk.DeleteOperation(key, nil)}, nil
	})
	if err == nil || reads.Load() != 1 || applies.Load() != 1 {
		t.Fatalf("RunTransaction = %v after reads=%d, applies=%d, want one client attempt", err, reads.Load(), applies.Load())
	}
}

func TestRunTransactionCancellationStopsRetry(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	var reads, applies atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			reads.Add(1)
			return transactionSnapshot(req, 1), nil
		},
		write: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
			applies.Add(1)
			return nil, connect.NewError(connect.CodeAborted, errors.New("read guard changed"))
		},
	}, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			res, err := next(ctx, req)
			if req.Spec().Procedure == pbconnect.DocumentServiceApplyProcedure {
				cancel()
			}
			return res, err
		}
	})))
	_, err := client.RunTransaction(ctx, []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
		return []sdk.Operation{sdk.DeleteOperation(key, nil)}, nil
	})
	if !errors.Is(err, context.Canceled) || reads.Load() != 1 || applies.Load() != 1 {
		t.Fatalf("RunTransaction = %v with reads=%d, applies=%d, want cancellation without retry", err, reads.Load(), applies.Load())
	}
}

func transactionSnapshot(req *pb.BatchGetRequest, stamp int, missing ...int) *pb.BatchGetResponse {
	skip := make(map[int]bool, len(missing))
	for _, index := range missing {
		skip[index] = true
	}
	res := &pb.BatchGetResponse{}
	for i, key := range req.GetKeys() {
		result := &pb.BatchGetResult{Result: &pb.BatchGetResult_Found{Found: &pb.Document{
			Key: key, CreateTime: timestamppb.New(testTime(0)), UpdateTime: timestamppb.New(testTime(stamp)),
		}}}
		if skip[i] {
			result.Result = &pb.BatchGetResult_Missing{Missing: key}
		}
		res.Results = append(res.Results, result)
	}
	return res
}

func wireKey(key sdk.Key) *pb.DocumentKey {
	return &pb.DocumentKey{Collection: string(key.Collection), Id: string(key.ID)}
}

type transactionTestServer struct {
	pbconnect.UnimplementedDocumentServiceHandler
	read  func(*pb.BatchGetRequest) (*pb.BatchGetResponse, error)
	write func(*pb.ApplyRequest) (*pb.ApplyResponse, error)
}

func (s transactionTestServer) BatchGet(_ context.Context, req *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error) {
	res, err := s.read(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(res), nil
}

func (s transactionTestServer) Apply(_ context.Context, req *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error) {
	res, err := s.write(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(res), nil
}

func newTransactionTestServer(t *testing.T, implementation transactionTestServer) *httptest.Server {
	t.Helper()
	_, handler := pbconnect.NewDocumentServiceHandler(implementation)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func newTransactionTestClient(t *testing.T, implementation transactionTestServer, options ...connect.ClientOption) *sdk.Namespace {
	t.Helper()
	server := newTransactionTestServer(t, implementation)
	return sdk.NewClient(server.Client(), server.URL, options...).Namespace("test")
}
