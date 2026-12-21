package integration

import (
	"context"
	"fmt"
	"github.com/anaregdesign/camp/workerpool"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// Run through benchmarks/projection.sh. The fixture must own an empty Keyspace
// with exactly one publisher, a single partition and a protected Group.
func TestLiveProjectionBenchmark(t *testing.T) {
	if os.Getenv("FLASHLIGHT_PROJECTION_BENCHMARK") != "disposable" {
		t.Skip("needs the isolated projection fixture")
	}
	db, err := config.LoadRebuild(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	c, kv, err := command.OpenHitch(db)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	// Only the readiness read is retried. Never retry an uncertain write.
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err = hitchstore.Open(ctx, kv, nil); err == hitchstore.ErrUninitialized {
			break
		}
		if err == nil || time.Now().After(deadline) {
			t.Fatalf("waiting for empty Keyspace: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	feed := &document.ChangeFeed{Topic: "changes", Partitions: 1, Collections: []string{"orders"}}
	index := document.IndexDefinition{Collection: "orders", Name: "by_status", Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}}, Async: true, Count: true}
	if err := hitchstore.Initialize(ctx, kv, []document.IndexDefinition{index}, feed); err != nil {
		t.Fatal(err)
	}
	attempts := make(projectionWrites)
	store, err := hitchstore.Open(ctx, kv, attempts)
	if err != nil {
		t.Fatal(err)
	}
	writer := document.NewService("test", store)
	wc, ws, err := command.OpenHitch(db)
	if err != nil {
		t.Fatal(err)
	}
	defer wc.Close()
	worker, err := hitchstore.Open(ctx, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := worker.ProjectionTask(ctx, os.Getenv("FLASHLIGHT_NAMESPACE"), document.Subscription{Group: document.ProjectionGroup, Consumer: "project"}, "")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := workerpool.New(workerpool.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Register(task); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var workerErr error
	go func() {
		defer close(done)
		workerErr = pool.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
		if workerErr != nil {
			t.Errorf("worker: %v", workerErr)
		}
	}()

	var target uint64
	fmt.Println("case,keys,writes,apply_calls,committed,not_applied,unknown,apply_p95_ms,apply_p99_ms,elapsed_ms,drain_ms,events_s")
	for _, workload := range []projectionWorkload{
		{"warmup", 32, 32, 8, 4},
		{"one", 1, 128, 1, 4},
		{"cycle16", 16, 256, 16, 4},
		{"cycle64", 64, 256, 16, 4},
		{"cycle192", 192, 384, 16, 4},
		{"single", 192, 384, 1, 4},
		{"hot_count", 192, 384, 16, 1},
		{"spread", 192, 384, 16, 192},
		{"skew", 192, 768, 16, 4},
		{"cycle1024", 1024, 1024, 16, 4},
		{"cycle10000", 10000, 10000, 16, 4},
	} {
		clear(attempts)
		expected := make(map[string]projectionValue)
		var latencies []time.Duration
		var elapsed, drain time.Duration
		for begin := 0; begin < workload.writes; begin += 256 {
			start := time.Now()
			for i := begin; i < min(begin+256, workload.writes); i += workload.batch {
				var ops []document.Operation
				for n := i; n < min(i+workload.batch, workload.writes); n++ {
					id, value := workload.row(n)
					expected[id] = value
					ops = append(ops, document.Operation{Kind: document.Put, Key: document.Key{Collection: "orders", ID: id}, Body: &pb.MapValue{Fields: map[string]*pb.Value{
						"status":  {Kind: &pb.Value_StringValue{StringValue: value.status}},
						"payload": {Kind: &pb.Value_StringValue{StringValue: value.payload}},
					}}})
				}
				sent := time.Now()
				if _, err := writer.Apply(ctx, ops); err != nil {
					t.Fatalf("%s write %d: %v, outcomes %v", workload.name, i, err, attempts)
				}
				latencies = append(latencies, time.Since(sent))
				target += uint64(len(ops))
			}
			last := time.Now()
			// Knowing the precise publication count avoids a false zero lag
			// when messages are still in the Outbox.
			for {
				state, err := kv.Inspect(ctx, hitch.Subscription{TopicID: feed.Topic, Group: document.ProjectionGroup})
				if err != nil {
					t.Fatal(err)
				}
				if state.NextOffset > target || state.EndOffset > target || state.OffsetExpired {
					t.Fatal("unexpected position", state.NextOffset, state.EndOffset, target)
				}
				if state.NextOffset == target && state.EndOffset == target {
					break
				}
				select {
				case <-done:
					t.Fatalf("worker stopped at %d/%d", state.NextOffset, target)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(10 * time.Millisecond):
				}
			}
			end := time.Now()
			drain += end.Sub(last)
			elapsed += end.Sub(start)
		}
		keys := len(expected)
		if keys != workload.keys {
			t.Fatalf("%s produced %d unique keys", workload.name, keys)
		}
		workload.verify(t, ctx, writer, expected)
		if attempts["committed"] != len(latencies) || attempts["unknown"] != 0 {
			t.Fatalf("%s unexpected outcomes %v for %d writes", workload.name, attempts, len(latencies))
		}
		slices.Sort(latencies)
		quantileMS := func(percent int) float64 {
			return latencies[(percent*len(latencies)+99)/100-1].Seconds() * 1000
		}
		fmt.Printf("%s,%d,%d,%d,%d,%d,%d,%.3f,%.3f,%.3f,%.3f,%.2f\n",
			workload.name, keys, workload.writes, len(latencies), attempts["committed"], attempts["not_applied"], attempts["unknown"], quantileMS(95), quantileMS(99),
			elapsed.Seconds()*1000, drain.Seconds()*1000, float64(workload.writes)/elapsed.Seconds())
	}
}

// The only writer issues calls synchronously and owns this observer.
type projectionWrites map[string]int

func (o projectionWrites) ObserveHitchCommit(_ time.Duration, outcome string) { o[outcome]++ }
func (projectionWrites) ObserveHitchReady(string, bool)                       {}
func (projectionWrites) ObserveQueryWork(int, int, int)                       {}

type projectionWorkload struct {
	name                        string
	keys, writes, batch, tuples int
}
type projectionValue struct{ status, payload string }

func (w projectionWorkload) row(i int) (string, projectionValue) {
	key := i % w.keys
	if w.name == "skew" {
		// 12 of each 16 updates go to the same twelve documents.
		if i%16 < 12 {
			key = i % 16
		} else {
			key = 12 + (i/16*4+i%16-12)%(w.keys-12)
		}
	}
	prefix := "a"
	if key%2 == 1 {
		prefix = "z"
	}
	id := fmt.Sprintf("%s%s-%05d", prefix, w.name, key)
	status := w.name + strconv.Itoa((key+i/w.keys)%w.tuples)
	return id, projectionValue{status, strconv.Itoa(i)}
}

func (w projectionWorkload) verify(t *testing.T, ctx context.Context, s *document.Service, expected map[string]projectionValue) {
	t.Helper()
	for index := range w.tuples {
		status := w.name + strconv.Itoa(index)
		query := document.Query{Collection: "orders", Index: "by_status", EqualPrefix: []document.Scalar{{Type: document.StringField, String: status}}}
		count, err := s.Count(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		query.AllowEventual = true
		query.PageSize = document.MaxPageSize
		seen := uint64(0)
		for {
			page, err := s.Query(ctx, query, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, doc := range page.Documents {
				id := doc.Key.Id
				want, ok := expected[id]
				if !ok || want.status != status || doc.Fields["status"].GetStringValue() != status || doc.Fields["payload"].GetStringValue() != want.payload {
					t.Fatalf("%s duplicate or stale covering row %s", status, id)
				}
				delete(expected, id)
				seen++
			}
			if page.NextToken == "" {
				break
			}
			query.PageToken = page.NextToken
		}
		if seen != count {
			t.Fatalf("%s count %d, got %d covering rows", status, count, seen)
		}
	}
	if len(expected) > 0 {
		t.Fatalf("%s missing %d covering rows", w.name, len(expected))
	}
}
