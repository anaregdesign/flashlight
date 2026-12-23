package direct_test

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestDocumentTTL(t *testing.T) {
	s := hitchtest.New()
	ctx := t.Context()
	if err := hitchstore.Initialize(ctx, s, nil, nil, "temporary"); err != nil {
		t.Fatal(err)
	}
	_, local, remote := clients(t, s)
	key := sdk.Key{Collection: "temporary", ID: "a"}
	original, err := sdk.PutOperation(key, `{"count":1}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, now := range []time.Time{time.UnixMicro(-62135596800000000), time.UnixMicro(0), time.UnixMicro(253402300799999999)} {
		op, err := original.WithTTL(now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := local.RunTransaction(ctx, []sdk.Key{key}, func(context.Context, []sdk.BatchGetResult) ([]sdk.Operation, error) {
			return []sdk.Operation{op}, nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := remote.Patch(ctx, key, `{"count":2}`, sdk.DocumentMask{"count"}, nil); err != nil {
			t.Fatal(err)
		}
		for _, db := range []*sdk.Namespace{local, remote} {
			doc, err := db.Get(ctx, key, sdk.DocumentMask{})
			if err != nil || doc.ExpireTime == nil || !doc.ExpireTime.Equal(now) || len(doc.Fields) > 0 {
				t.Fatalf("masked after patch: %+v, %v", doc, err)
			}
		}
		if _, err := remote.Apply(ctx, original); err != nil {
			t.Fatal(err)
		}
		if doc, err := local.Get(ctx, key); err != nil || doc.ExpireTime != nil {
			t.Fatal("full Put retained expiration", doc, err)
		}
	}
	for _, now := range []time.Time{time.Unix(0, 1), time.UnixMicro(-62135596800000001), time.UnixMicro(253402300800000000)} {
		_, err := original.WithTTL(now)
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	patch, err := sdk.PatchOperation(key, `{}`, sdk.DocumentMask{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []sdk.Operation{patch, sdk.DeleteOperation(key, nil), sdk.CheckOperation(key, sdk.Exists(true)), {}} {
		_, err := op.WithTTL(time.Unix(0, 0))
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	forbidden, err := sdk.PutOperation(sdk.Key{Collection: "other", ID: "a"}, `{}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	forbidden, err = forbidden.WithTTL(time.UnixMicro(0))
	if err != nil {
		t.Fatal(err)
	}
	before := s.Attempts()
	_, err = remote.Apply(ctx, original, forbidden)
	requireCode(t, err, connect.CodeInvalidArgument)
	if before != s.Attempts() {
		t.Fatal("disabled scope reached submission")
	}
}

type blockTTL struct {
	*hitchtest.Space
	calls    atomic.Int32
	finished atomic.Bool
}

func (s *blockTTL) Scan(ctx context.Context, req *hitch.ScanRequest) (*hitch.ScanResponse, error) {
	s.calls.Add(1)
	<-ctx.Done()
	s.finished.Store(true)
	return nil, ctx.Err()
}

func TestDocumentTTLLifetime(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			s := &blockTTL{Space: hitchtest.New()}
			var policy []string
			if enabled {
				policy = []string{"sessions", "cases"}
			}
			if err := hitchstore.Initialize(t.Context(), s.Space, nil, nil, policy...); err != nil {
				t.Fatal(err)
			}
			rt, err := direct.Open(t.Context(), direct.Config{Namespaces: []hitchstore.Keyspace{s}, Callers: map[string]string{"app": ""}, CollectTTL: true})
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if s.calls.Load() != 0 {
				t.Fatal("opening an RPC runtime started TTL work")
			}
			pool, err := workerpool.New(workerpool.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			if err := rt.RegisterWorkers(pool); err != nil {
				t.Fatal(err)
			}
			wantRegistered := 0
			if enabled {
				wantRegistered = 1
			}
			if got := pool.Stats().Registered; got != wantRegistered {
				t.Fatalf("registered TTL Tasks=%d, want %d", got, wantRegistered)
			}
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if s.calls.Load() != 0 {
				t.Fatal("registered TTL work ran before the pool started")
			}
			work, stop := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- pool.Run(work) }()
			<-pool.Started()
			time.Sleep(900 * time.Millisecond)
			synctest.Wait()
			if s.calls.Load() != 0 {
				t.Fatal("TTL scan started before the first one-second delay")
			}
			time.Sleep(200 * time.Millisecond)
			synctest.Wait()
			if enabled {
				used := pool.Stats().Used
				if used.Workers != 1 || used.Receivers != 0 || used.Bytes != 17<<20 {
					t.Fatalf("TTL cost vector %+v", used)
				}
			}
			rt.Drain()
			stop()
			rt.Close()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			rt.Close()
			time.Sleep(time.Minute)
			if s.calls.Load() > 1 || (s.calls.Load() == 1) != enabled || s.finished.Load() != enabled {
				t.Fatalf("enabled=%v calls=%d finished=%v", enabled, s.calls.Load(), s.finished.Load())
			}
		})
	}
}
