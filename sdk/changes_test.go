package sdk_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type changeServer struct {
	pbconnect.UnimplementedDocumentServiceHandler
	pull func(*pb.PullChangesRequest) (*pb.PullChangesResponse, error)
	ack  func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error)
}

func (s changeServer) PullChanges(_ context.Context, req *connect.Request[pb.PullChangesRequest]) (*connect.Response[pb.PullChangesResponse], error) {
	msg, err := s.pull(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}

func (s changeServer) AckChanges(_ context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	msg, err := s.ack(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(msg), nil
}

// Keep the Connect codecs and run without sockets so synctest can advance
// the poll timer deterministically.
func changeClient(s changeServer) *sdk.Client {
	_, handler := pbconnect.NewDocumentServiceHandler(s)
	transport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	return sdk.NewClient(&http.Client{Transport: transport}, "http://flashlight.test")
}

func changePair() *pb.PullChangesResponse {
	key := &pb.DocumentKey{Collection: "items", Id: "first"}
	updated := timestamppb.New(testTime(1))
	return &pb.PullChangesResponse{
		Changes: []*pb.DocumentChange{
			{EventId: bytes.Repeat([]byte{1}, 32), Offset: 0, Key: key, UpdateTime: updated},
			{EventId: bytes.Repeat([]byte{2}, 32), Offset: 1, Key: key, UpdateTime: updated, Deleted: true},
		},
		AckToken: bytes.Repeat([]byte{3}, 32), EndOffset: 2,
	}
}

func TestWatchRedeliversFailedPrefixAndConfirmsWholeDelivery(t *testing.T) {
	sub := sdk.Subscription{Consumer: "worker", Partition: 3, RequireOrigin: true}
	failed := errors.New("effect not durable")
	var calls []uint64
	var pulls, acks int
	client := changeClient(changeServer{
		pull: func(req *pb.PullChangesRequest) (*pb.PullChangesResponse, error) {
			pulls++
			if req.Consumer != sub.Consumer || req.Partition != sub.Partition || req.RequireOrigin != (pulls == 1) {
				t.Fatalf("unexpected poll %d: %v", pulls, req)
			}
			if pulls > 2 {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("disconnected"))
			}
			return changePair(), nil
		},
		ack: func(req *pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
			acks++
			want := &pb.AckChangesRequest{Consumer: sub.Consumer, Partition: sub.Partition, AckToken: changePair().AckToken}
			if !proto.Equal(req, want) || !slices.Equal(calls, []uint64{0, 1, 0, 1}) {
				t.Fatalf("unexpected ACK %v after %v", req, calls)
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
		if len(calls) == 2 {
			return failed
		}
		return nil
	}
	if err := client.Watch(t.Context(), sub, handle); !errors.Is(err, failed) || acks != 0 || pulls != 1 {
		t.Fatalf("first watch: %v, %d polls, %d ACKs", err, pulls, acks)
	}
	sub.RequireOrigin = false
	if err := client.Watch(t.Context(), sub, handle); connect.CodeOf(err) != connect.CodeUnavailable || acks != 1 || pulls != 3 {
		t.Fatalf("restart: %v, %d polls, %d ACKs", err, pulls, acks)
	}
}

func TestWatchStopsOnExpiredOffset(t *testing.T) {
	client := changeClient(changeServer{pull: func(*pb.PullChangesRequest) (*pb.PullChangesResponse, error) {
		return &pb.PullChangesResponse{OffsetExpired: true, NextOffset: 2, OldestOffset: 5, EndOffset: 8}, nil
	}})
	sub := sdk.Subscription{Consumer: "worker"}
	d, err := client.PullChanges(t.Context(), sub)
	if !errors.Is(err, sdk.ErrOffsetExpired) || d.NextOffset != 2 || d.OldestOffset != 5 || d.EndOffset != 8 || len(d.AckToken) != 0 {
		t.Fatalf("expired pull: %v, %v", d, err)
	}
	err = client.Watch(t.Context(), sub, func(context.Context, sdk.Change) error {
		t.Fatal("expired delivery invoked handler")
		return nil
	})
	if !errors.Is(err, sdk.ErrOffsetExpired) {
		t.Fatalf("watch: %v", err)
	}
}

func TestWatchIdlePollAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		polls := 0
		client := changeClient(changeServer{pull: func(req *pb.PullChangesRequest) (*pb.PullChangesResponse, error) {
			polls++
			if polls > 2 || req.RequireOrigin != (polls == 1) {
				t.Fatalf("poll %d: %v", polls, req)
			}
			return &pb.PullChangesResponse{}, nil
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		err := client.Watch(ctx, sdk.Subscription{Consumer: "worker", RequireOrigin: true}, func(context.Context, sdk.Change) error {
			t.Fatal("empty delivery invoked handler")
			return nil
		})
		if polls != 2 || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%d polls: %v", polls, err)
		}
	})
}

func TestWatchCancellationBeforeAck(t *testing.T) {
	client := changeClient(changeServer{pull: func(*pb.PullChangesRequest) (*pb.PullChangesResponse, error) { return changePair(), nil }})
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
	for name, breakPair := range map[string]func(*pb.PullChangesResponse){
		"missing token":   func(d *pb.PullChangesResponse) { d.AckToken = nil },
		"offset gap":      func(d *pb.PullChangesResponse) { d.Changes[1].Offset++ },
		"invalid time":    func(d *pb.PullChangesResponse) { d.Changes[1].UpdateTime = nil },
		"missing ID":      func(d *pb.PullChangesResponse) { d.Changes[1].EventId = nil },
		"truncated range": func(d *pb.PullChangesResponse) { d.EndOffset-- },
	} {
		t.Run(name, func(t *testing.T) {
			client := changeClient(changeServer{pull: func(*pb.PullChangesRequest) (*pb.PullChangesResponse, error) {
				d := changePair()
				breakPair(d)
				return d, nil
			}})
			err := client.Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error {
				t.Fatal("partially decoded delivery invoked handler")
				return nil
			})
			if err == nil {
				t.Fatal("watch accepted malformed response")
			}
		})
	}
}

func TestWatchStopsOnAckFailureOrWrongOffset(t *testing.T) {
	for _, lost := range []bool{true, false} {
		polls, acks := 0, 0
		client := changeClient(changeServer{
			pull: func(*pb.PullChangesRequest) (*pb.PullChangesResponse, error) {
				polls++
				if polls > 1 {
					t.Fatal("watch continued after failed ACK")
				}
				return changePair(), nil
			},
			ack: func(*pb.AckChangesRequest) (*pb.AckChangesResponse, error) {
				acks++
				if lost {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("ACK lost"))
				}
				return &pb.AckChangesResponse{NextOffset: 1}, nil
			},
		})
		err := client.Watch(t.Context(), sdk.Subscription{Consumer: "worker"}, func(context.Context, sdk.Change) error { return nil })
		if err == nil || acks != 1 || (lost && connect.CodeOf(err) != connect.CodeUnavailable) {
			t.Fatalf("%d ACKs: %v", acks, err)
		}
	}
}
