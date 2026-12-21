package sdk_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go"
)

func TestTransactionLimiterBoundsQueueAndHonorsDeadline(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	var reads, applies atomic.Int32
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			reads.Add(1)
			return transactionSnapshot(req, 1), nil
		},
		write: func(*pb.ApplyRequest) (*pb.ApplyResponse, error) {
			applies.Add(1)
			return &pb.ApplyResponse{}, nil
		},
	})
	limiter, err := sdk.NewTransactionLimiter(client, 1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := sdk.NewTransactionLimiter(client, 1)
	if err != nil {
		t.Fatal(err)
	}
	transactionCtx, stop := context.WithCancel(t.Context())
	defer stop()
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := limiter.RunTransaction(transactionCtx, []sdk.Key{key}, func(ctx context.Context, _ []sdk.BatchGetResult) ([]sdk.Operation, error) {
			close(entered)
			select {
			case <-release:
				return []sdk.Operation{sdk.DeleteOperation(key, nil)}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first transaction did not enter its callback: %v", err)
	}
	readOnly := func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) { return nil, nil }
	waiting, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := limiter.RunTransaction(waiting, []sdk.Key{key}, readOnly); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting transaction = %v, want deadline exceeded", err)
	}
	if got := reads.Load(); got != 1 {
		t.Fatalf("waiting transaction sent a BatchGet: total reads = %d", got)
	}
	if _, err := other.RunTransaction(t.Context(), []sdk.Key{{Collection: "items", ID: "b"}}, readOnly); err != nil {
		t.Fatalf("different limiter could not run while the first was occupied: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first transaction: %v", err)
	}
	if _, err := limiter.RunTransaction(t.Context(), []sdk.Key{key}, readOnly); err != nil {
		t.Fatalf("transaction after slot release: %v", err)
	}
	if reads.Load() != 3 || applies.Load() != 3 {
		t.Fatalf("reads=%d, applies=%d, want three guarded transactions", reads.Load(), applies.Load())
	}
}

func TestTransactionLimiterRejectsReentrantCallback(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "a"}
	client := newTransactionTestClient(t, transactionTestServer{
		read: func(req *pb.BatchGetRequest) (*pb.BatchGetResponse, error) {
			return transactionSnapshot(req, 1), nil
		},
	})
	limiter, err := sdk.NewTransactionLimiter(client, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err = limiter.RunTransaction(ctx, []sdk.Key{key}, func(ctx context.Context, _ []sdk.BatchGetResult) ([]sdk.Operation, error) {
		_, err := limiter.RunTransaction(ctx, []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
			return nil, nil
		})
		return nil, err
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("recursive transaction = %v, want invalid argument", err)
	}
}
