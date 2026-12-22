package sdk_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type changeServer struct {
	pbconnect.UnimplementedDocumentServiceHandler
	watch func(context.Context, *pb.WatchChangesRequest, *connect.ServerStream[pb.WatchChangesResponse]) error
	ack   func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error)
}

func (s changeServer) WatchChanges(ctx context.Context, req *connect.Request[pb.WatchChangesRequest], stream *connect.ServerStream[pb.WatchChangesResponse]) error {
	return s.watch(ctx, req.Msg, stream)
}

func (s changeServer) AckChanges(_ context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	msg, err := s.ack(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}

func changeClient(t *testing.T, s changeServer) *sdk.Namespace {
	t.Helper()
	if s.ack == nil {
		s.ack = func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
			t.Error("unexpected ACK")
			return nil, connect.NewError(connect.CodeAborted, errors.New("unexpected ACK"))
		}
	}
	_, handler := pbconnect.NewDocumentServiceHandler(s)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return sdk.NewClient(server.Client(), server.URL).Namespace("test")
}

func changePair() *pb.WatchChangesResponse {
	key := &pb.DocumentKey{Collection: "items", Id: "first"}
	updated := timestamppb.New(testTime(1))
	return &pb.WatchChangesResponse{
		Changes: []*pb.DocumentChange{
			{EventId: bytes.Repeat([]byte{1}, 32), Offset: 0, Key: key, UpdateTime: updated},
			{EventId: bytes.Repeat([]byte{2}, 32), Offset: 1, Key: key, UpdateTime: updated, Deleted: true},
		},
		AckToken: bytes.Repeat([]byte{3}, 32), EndOffset: 2,
	}
}

func oneDelivery(msg *pb.WatchChangesResponse) changeServer {
	return changeServer{watch: func(_ context.Context, _ *pb.WatchChangesRequest, stream *connect.ServerStream[pb.WatchChangesResponse]) error {
		if err := stream.Send(msg); err != nil {
			return err
		}
		return connect.NewError(connect.CodeAborted, errors.New("assignment ended"))
	}}
}

func TestWatchChangesValidatesBeforeOpening(t *testing.T) {
	client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		t.Error("invalid subscription reached transport")
		return nil, errors.New("unexpected request")
	})}, "http://flashlight.test").Namespace("test")
	for _, sub := range []sdk.Subscription{{}, {Consumer: "worker", Partition: 131072}, {Consumer: string(bytes.Repeat([]byte("w"), 65))}} {
		if _, err := client.WatchChanges(t.Context(), sub); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("invalid subscription %+v: %v", sub, err)
		}
	}
}

func TestWatchChangesReconnectsFromDurablePosition(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sub := sdk.Subscription{Consumer: "worker", Partition: 131071, RequireOrigin: true}
	var opens atomic.Int32
	disconnect := make(chan struct{})
	client := changeClient(t, changeServer{
		watch: func(ctx context.Context, req *pb.WatchChangesRequest, stream *connect.ServerStream[pb.WatchChangesResponse]) error {
			n := opens.Add(1)
			if req.Consumer != sub.Consumer || req.Partition != sub.Partition || req.RequireOrigin != (n <= 2) {
				t.Errorf("unexpected open %d: %v", n, req)
			}
			switch n {
			case 1:
				// No assignment frame yet. A retry must retain RequireOrigin.
				return connect.NewError(connect.CodeUnavailable, errors.New("no leader"))
			case 2:
				if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
					return err
				}
				select {
				case <-disconnect:
					panic(http.ErrAbortHandler)
				case <-ctx.Done():
					return ctx.Err()
				}
			case 3, 4:
				// A clean EOF leaves the same assignment and delivery outstanding.
				return stream.Send(changePair())
			case 5:
				// A new assignment may include a later event and has a fresh token.
				d := changePair()
				d.AckToken = bytes.Repeat([]byte{4}, 32)
				d.Changes = append(d.Changes, &pb.DocumentChange{EventId: bytes.Repeat([]byte{5}, 32), Offset: 2, Key: d.Changes[0].Key, UpdateTime: timestamppb.New(testTime(2))})
				d.EndOffset++
				if err := stream.Send(d); err != nil {
					return err
				}
			default:
				t.Errorf("reopened a fenced stream: %d", n)
			}
			return connect.NewError(connect.CodeAborted, errors.New("assignment taken over"))
		},
	})
	stream, err := client.WatchChanges(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	ready, err := stream.Receive()
	if err != nil || len(ready.Changes) != 0 || len(ready.AckToken) != 0 {
		t.Fatalf("readiness: %+v, %v", ready, err)
	}
	close(disconnect)
	for i := range 2 {
		d, err := stream.Receive()
		if err != nil || d.NextOffset != 0 || d.EndOffset != 2 || len(d.Changes) != 2 || !bytes.Equal(d.AckToken, changePair().AckToken) {
			t.Fatalf("delivery %d: %+v, %v", i, d, err)
		}
		for j, c := range d.Changes {
			if c.Offset != uint64(j) || !bytes.Equal(c.EventID, changePair().Changes[j].EventId) {
				t.Fatalf("change %d: %v", j, c)
			}
		}
	}
	reassigned, err := stream.Receive()
	if err != nil || reassigned.NextOffset != 0 || len(reassigned.Changes) != 3 || !bytes.Equal(reassigned.AckToken, bytes.Repeat([]byte{4}, 32)) {
		t.Fatalf("new assignment: %+v, %v", reassigned, err)
	}
	for i, event := range changePair().Changes {
		if !bytes.Equal(reassigned.Changes[i].EventID, event.EventId) {
			t.Fatalf("missing event after reassignment: %d", i)
		}
	}
	if _, err := stream.Receive(); connect.CodeOf(err) != connect.CodeAborted || opens.Load() != 5 {
		t.Fatalf("fenced stream: %v, %d opens", err, opens.Load())
	}
}

func TestWatchChangesReconnectsOnMidFrameDisconnect(t *testing.T) {
	for _, fault := range []error{
		&net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET},
		&net.OpError{Op: "read", Net: "tcp", Err: net.ErrClosed},
		connect.NewError(connect.CodeCanceled, errors.New("connection closed")),
	} {
		t.Run(fault.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, handler := pbconnect.NewDocumentServiceHandler(oneDelivery(changePair()))
				var attempts atomic.Int32
				client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					rec := httptest.NewRecorder()
					if attempts.Add(1) == 1 {
						rec.Header().Set("Content-Type", "application/connect+proto")
						res := rec.Result()
						// A partial Connect message body must never escape to the caller.
						res.Body = io.NopCloser(io.MultiReader(bytes.NewReader([]byte{0, 0, 0, 0, 2, 1}), iotest.ErrReader(fault)))
						return res, nil
					}
					handler.ServeHTTP(rec, r)
					return rec.Result(), nil
				})}, "http://flashlight.test").Namespace("test")
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				stream, err := client.WatchChanges(ctx, sdk.Subscription{Consumer: "worker"})
				if err != nil {
					t.Fatal(err)
				}
				defer stream.Close()
				d, err := stream.Receive()
				if err != nil || len(d.Changes) != 2 || attempts.Load() != 2 {
					t.Fatalf("delivery after %d attempts: %+v, %v", attempts.Load(), d, err)
				}
			})
		})
	}
}

func TestWatchChangesRetriesPeerResetButNotInternalStatus(t *testing.T) {
	var attempts atomic.Int32
	_, handler := pbconnect.NewDocumentServiceHandler(changeServer{watch: func(_ context.Context, req *pb.WatchChangesRequest, stream *connect.ServerStream[pb.WatchChangesResponse]) error {
		switch attempts.Add(1) {
		case 1:
			if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
				return err
			}
			panic(http.ErrAbortHandler)
		case 2:
			if req.RequireOrigin {
				t.Error("reset reused the origin after readiness")
			}
			return connect.NewError(connect.CodeInternal, errors.New("stream error: stream ID 3; INTERNAL_ERROR; received from peer"))
		default:
			return connect.NewError(connect.CodeAborted, errors.New("unexpected retry"))
		}
	}})
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := sdk.NewClient(server.Client(), server.URL).Namespace("test")
	stream, err := client.WatchChanges(ctx, sdk.Subscription{Consumer: "worker", RequireOrigin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := stream.Receive(); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Receive(); !connect.IsWireError(err) || connect.CodeOf(err) != connect.CodeInternal || attempts.Load() != 2 {
		t.Fatalf("status after %d attempts: %v", attempts.Load(), err)
	}
}

func TestWatchChangesStopsOnServerStatus(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeCanceled, connect.CodeFailedPrecondition, connect.CodePermissionDenied} {
		t.Run(code.String(), func(t *testing.T) {
			var attempts atomic.Int32
			client := changeClient(t, changeServer{watch: func(context.Context, *pb.WatchChangesRequest, *connect.ServerStream[pb.WatchChangesResponse]) error {
				if attempts.Add(1) != 1 {
					return connect.NewError(connect.CodeAborted, errors.New("unexpected retry"))
				}
				return connect.NewError(code, errors.New("terminal status"))
			}})
			stream, err := client.WatchChanges(t.Context(), sdk.Subscription{Consumer: "worker"})
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if _, err := stream.Receive(); connect.CodeOf(err) != code || attempts.Load() != 1 {
				t.Fatalf("server status %v after %d attempts", err, attempts.Load())
			}
		})
	}
}

func TestWatchRedeliversFailedPrefixAndConfirmsWholeDelivery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	sub := sdk.Subscription{Consumer: "worker", Partition: 131071, RequireOrigin: true}
	// A retryable transport code returned by the handler is still a handler error.
	failed := connect.NewError(connect.CodeUnavailable, errors.New("effect not durable"))
	var calls []uint64
	var opens, acks, handled atomic.Int32
	client := changeClient(t, changeServer{
		watch: func(_ context.Context, req *pb.WatchChangesRequest, stream *connect.ServerStream[pb.WatchChangesResponse]) error {
			n := opens.Add(1)
			if req.Consumer != sub.Consumer || req.Partition != sub.Partition || req.RequireOrigin != (n == 1) || n > 2 {
				t.Errorf("unexpected subscription %d: %v", n, req)
			}
			for range 2 {
				if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
					return err
				}
			}
			if err := stream.Send(changePair()); err != nil {
				return err
			}
			return connect.NewError(connect.CodeAborted, errors.New("assignment ended"))
		},
		ack: func(req *pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
			acks.Add(1)
			want := &pb.AckChangesRequest{Namespace: "test", Consumer: sub.Consumer, Partition: sub.Partition, AckToken: changePair().AckToken}
			if !proto.Equal(req, want) || handled.Load() != 4 {
				t.Errorf("unexpected ACK %v after %d callbacks", req, handled.Load())
			}
			return &pb.AckChangesResponse{NextOffset: 2}, nil
		},
	})
	handle := func(_ context.Context, change sdk.Change) error {
		calls = append(calls, change.Offset)
		if change.Key != (sdk.Key{Collection: "items", ID: "first"}) || !change.UpdateTime.Equal(testTime(1)) ||
			change.Deleted != (change.Offset == 1) || !bytes.Equal(change.EventID, changePair().Changes[change.Offset].EventId) {
			t.Fatalf("wrong change %v", change)
		}
		if handled.Add(1) == 2 {
			return failed
		}
		return nil
	}
	if err := client.Watch(ctx, sub, handle); !errors.Is(err, failed) || acks.Load() != 0 || opens.Load() != 1 {
		t.Fatalf("first watch: %v, %d opens, %d ACKs", err, opens.Load(), acks.Load())
	}
	sub.RequireOrigin = false
	if err := client.Watch(ctx, sub, handle); connect.CodeOf(err) != connect.CodeAborted || acks.Load() != 1 || opens.Load() != 2 || !slices.Equal(calls, []uint64{0, 1, 0, 1}) {
		t.Fatalf("restart: %v, %v, %d opens, %d ACKs", err, calls, opens.Load(), acks.Load())
	}
}

func TestWatchStopsOnExpiredOffset(t *testing.T) {
	client := changeClient(t, oneDelivery(&pb.WatchChangesResponse{OffsetExpired: true, NextOffset: 2, OldestOffset: 5, EndOffset: 8}))
	sub := sdk.Subscription{Consumer: "worker"}
	stream, err := client.WatchChanges(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	d, err := stream.Receive()
	if !errors.Is(err, sdk.ErrOffsetExpired) || d.NextOffset != 2 || d.OldestOffset != 5 || d.EndOffset != 8 || len(d.AckToken) != 0 {
		t.Fatalf("expired stream: %v, %v", d, err)
	}
	err = client.Watch(t.Context(), sub, func(context.Context, sdk.Change) error {
		t.Fatal("expired delivery invoked handler")
		return nil
	})
	if !errors.Is(err, sdk.ErrOffsetExpired) {
		t.Fatalf("watch: %v", err)
	}
}

func TestWatchChangesCloseInterruptsIdleReceive(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	closed := make(chan struct{})
	client := changeClient(t, changeServer{watch: func(ctx context.Context, _ *pb.WatchChangesRequest, stream *connect.ServerStream[pb.WatchChangesResponse]) error {
		defer close(closed)
		if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}})
	stream, err := client.WatchChanges(ctx, sdk.Subscription{Consumer: "worker"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Receive(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := stream.Receive(); done <- err }()
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("idle receive succeeded after Close")
		}
	case <-ctx.Done():
		t.Fatal("Close did not unblock Receive")
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("Close did not cancel the HTTP request")
	}
}

func TestWatchCancellationBeforeAck(t *testing.T) {
	client := changeClient(t, oneDelivery(changePair()))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := client.Watch(ctx, sdk.Subscription{Consumer: "worker"}, func(_ context.Context, c sdk.Change) error {
		if c.Deleted {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("watch: %v", err)
	}
}

func TestWatchRejectsMalformedDeliveryBeforeHandling(t *testing.T) {
	for name, breakPair := range map[string]func(*pb.WatchChangesResponse){
		"expiry with data": func(d *pb.WatchChangesResponse) { d.OffsetExpired = true },
		"short token":      func(d *pb.WatchChangesResponse) { d.AckToken = d.AckToken[:1] },
		"missing token":    func(d *pb.WatchChangesResponse) { d.AckToken = nil },
		"offset gap":       func(d *pb.WatchChangesResponse) { d.Changes[1].Offset++ },
		"invalid time":     func(d *pb.WatchChangesResponse) { d.Changes[1].UpdateTime = nil },
		"missing ID":       func(d *pb.WatchChangesResponse) { d.Changes[1].EventId = nil },
		"truncated range":  func(d *pb.WatchChangesResponse) { d.EndOffset-- },
	} {
		t.Run(name, func(t *testing.T) {
			d := changePair()
			breakPair(d)
			client := changeClient(t, oneDelivery(d))
			err := client.Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error {
				t.Fatal("partially decoded delivery invoked handler")
				return nil
			})
			if err == nil || errors.Is(err, sdk.ErrOffsetExpired) || connect.CodeOf(err) == connect.CodeAborted {
				t.Fatalf("watch skipped malformed response: %v", err)
			}
		})
	}
}

func TestWatchBoundsUnansweredAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, handler := pbconnect.NewDocumentServiceHandler(oneDelivery(changePair()))
		var acks atomic.Int32
		client := sdk.NewClient(&http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			if r.URL.Path == pbconnect.DocumentServiceAckChangesProcedure {
				acks.Add(1)
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			return rec.Result(), nil
		})}, "http://flashlight.test").Namespace("test")
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()
		err := client.Watch(ctx, sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error { return nil })
		if connect.CodeOf(err) != connect.CodeDeadlineExceeded || acks.Load() != 1 || time.Since(start) != 20*time.Second || ctx.Err() != nil {
			t.Fatalf("ACK: %v, %d attempts after %s, watch context: %v", err, acks.Load(), time.Since(start), ctx.Err())
		}
	})
}

func TestWatchStopsOnAckFailureOrWrongOffset(t *testing.T) {
	for _, lost := range []bool{true, false} {
		var acks atomic.Int32
		server := oneDelivery(changePair())
		server.ack = func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
			acks.Add(1)
			if lost {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("ACK lost"))
			}
			return &pb.AckChangesResponse{NextOffset: 1}, nil
		}
		client := changeClient(t, server)
		err := client.Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error { return nil })
		if err == nil || acks.Load() != 1 || connect.CodeOf(err) == connect.CodeAborted || (lost && connect.CodeOf(err) != connect.CodeUnavailable) {
			t.Fatalf("%d ACKs: %v", acks.Load(), err)
		}
	}
}

func TestWatchAcceptsFilteredProgressAndSurfacesExpiredAck(t *testing.T) {
	for _, expired := range []bool{false, true} {
		server := oneDelivery(changePair())
		server.ack = func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
			if expired {
				return nil, connect.NewError(connect.CodeOutOfRange, errors.New("expired"))
			}
			// The original ACK confirmed offsets 0 and 1. A duplicate ACK
			// returns the cursor after the selector skipped offsets 2 and 3.
			return &pb.AckChangesResponse{NextOffset: 4}, nil
		}
		err := changeClient(t, server).Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error { return nil })
		if expired {
			if !errors.Is(err, sdk.ErrOffsetExpired) || connect.CodeOf(err) != connect.CodeOutOfRange {
				t.Fatal(err)
			}
		} else if connect.CodeOf(err) != connect.CodeAborted {
			t.Fatalf("did not reach end of stream: %v", err)
		}
	}
}

func TestWatchChecksWholeDeliveryBeforeHandling(t *testing.T) {
	for _, tc := range []struct {
		name, collection, id string
		valid                bool
	}{
		{"limits", string(bytes.Repeat([]byte("A"), 64)), string(bytes.Repeat([]byte("b"), 256)), true},
		{"punctuation", "._-~", "aZ09", true},
		{"long collection", string(bytes.Repeat([]byte("c"), 65)), "a", false},
		{"long ID", "c", string(bytes.Repeat([]byte("a"), 257)), false},
		{"slash", "items", "a/b", false},
		{"whitespace", "order ", "a", false},
		{"unicode", "商品", "a", false},
		{"empty ID", "items", "", false},
		{"empty collection", "", "a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := changePair()
			d.Changes[1].Key = &pb.DocumentKey{Collection: tc.collection, Id: tc.id}
			server := oneDelivery(d)
			var ack atomic.Int32
			server.ack = func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
				ack.Add(1)
				return &pb.AckChangesResponse{NextOffset: 2}, nil
			}
			calls := 0
			err := changeClient(t, server).Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error { calls++; return nil })
			if tc.valid {
				if calls != 2 || ack.Load() != 1 || connect.CodeOf(err) != connect.CodeAborted {
					t.Fatalf("callbacks=%d ACK=%d err=%v", calls, ack.Load(), err)
				}
			} else if err == nil || calls != 0 || ack.Load() != 0 {
				t.Fatalf("invalid delivery reached handler: callbacks=%d ACK=%d err=%v", calls, ack.Load(), err)
			}
		})
	}
}
