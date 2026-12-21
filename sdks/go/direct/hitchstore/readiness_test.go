package hitchstore

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	hitch "github.com/anaregdesign/hitch/sdk"
)

type healthSpace struct {
	Keyspace
	get func(context.Context) (*hitch.GetResponse, error)
}

func (healthSpace) Name() string { return "test" }

func (s healthSpace) Get(ctx context.Context, _ *hitch.GetRequest) (*hitch.GetResponse, error) {
	return s.get(ctx)
}

func TestReadinessOnDemand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads, active atomic.Int32
		manifest := []byte("original")
		stores := map[string]*Store{}
		for i := range 32 {
			space := healthSpace{get: func(ctx context.Context) (*hitch.GetResponse, error) {
				reads.Add(1)
				if active.Add(1) > 8 {
					t.Error("unbounded parallelism")
				}
				defer active.Add(-1)
				time.Sleep(time.Millisecond)
				if i == 31 && reads.Load() > 32 && reads.Load() <= 64 {
					return &hitch.GetResponse{}, nil
				}
				return &hitch.GetResponse{Record: &hitch.Record{Value: manifest}}, ctx.Err()
			}}
			stores[strconv.Itoa(i)] = &Store{space: space, catalog: manifest}
		}
		ready := Readiness(stores)
		time.Sleep(time.Hour)
		if reads.Load() != 0 {
			t.Fatal("idle server polled storage")
		}
		var burst sync.WaitGroup
		for range 24 {
			burst.Go(func() {
				if !ready(t.Context()) {
					t.Error("healthy namespace failed readiness")
				}
			})
		}
		burst.Wait()
		if reads.Load() != 32 {
			t.Fatalf("probe burst issued %d reads", reads.Load())
		}
		time.Sleep(time.Second)
		if ready(t.Context()) {
			t.Fatal("reported ready with a missing manifest")
		}
		time.Sleep(time.Second)
		if !ready(t.Context()) {
			t.Fatal("did not recover")
		}
	})
}

func TestReadinessBoundsBlockedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		blocked := healthSpace{get: func(ctx context.Context) (*hitch.GetResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		ready := Readiness(map[string]*Store{"db": {space: blocked}})
		start := time.Now()
		if ready(t.Context()) || time.Since(start) >= 2*time.Second {
			t.Fatal("blocked storage was ready or exceeded the probe budget")
		}
	})
}
