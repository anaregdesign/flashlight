package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func indexedFixture(t *testing.T, count int) (*hitchtest.Space, *Store) {
	t.Helper()
	defs := make([]document.IndexDefinition, count)
	for i := range defs {
		defs[i] = document.IndexDefinition{Collection: "orders", Name: fmt.Sprintf("status-%d", i),
			Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}}}
	}
	space := hitchtest.New()
	if err := Initialize(t.Context(), space, defs, nil); err != nil {
		t.Fatal(err)
	}
	return space, openFixture(t, space)
}

func openFixture(t *testing.T, space Keyspace) *Store {
	t.Helper()
	store, err := Open(t.Context(), space, nil)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func putOrder(id, status, payload string) document.Operation {
	return document.Operation{Key: document.Key{Collection: "orders", ID: id}, Kind: document.Put,
		Body: &pb.MapValue{Fields: map[string]*pb.Value{
			"status":  {Kind: &pb.Value_StringValue{StringValue: status}},
			"payload": {Kind: &pb.Value_StringValue{StringValue: payload}},
		}}}
}

func TestApplyChecksExpandedCountAndWireBudgetBeforeSubmitting(t *testing.T) {
	t.Run("entry count after index expansion", func(t *testing.T) {
		space, store := indexedFixture(t, 4)
		svc := document.NewService("test", store)
		ops := make([]document.Operation, 22)
		for i := range ops {
			ops[i] = putOrder(fmt.Sprintf("%02d", i), "open", "")
		}
		// 21 creates use 126 entries. Two checks reach the exact limit.
		atLimit := append([]document.Operation(nil), ops[:21]...)
		for _, id := range []string{"missing-a", "missing-b"} {
			atLimit = append(atLimit, document.Operation{Key: document.Key{Collection: "orders", ID: id},
				Kind: document.Check, Precondition: &document.Precondition{Kind: document.ExistsCondition}})
		}
		if _, err := svc.Apply(t.Context(), atLimit); err != nil {
			t.Fatalf("batch at the Hitch count boundary: %v", err)
		}
		// Moving four existing index entries takes four extra tombstones per key.
		for i := range ops {
			ops[i] = putOrder(ops[i].Key.ID, "closed", "")
		}
		before := space.Attempts()
		if _, err := svc.Apply(t.Context(), ops); !errors.Is(err, document.ErrResourceLimit) || space.Attempts() != before {
			t.Fatalf("expanded batch reached Hitch: attempts=%d, error=%v", space.Attempts()-before, err)
		}
		page, err := svc.Query(t.Context(), document.Query{
			Collection: "orders", Index: "status-0",
			EqualPrefix: []document.Scalar{{Type: document.StringField, String: "open"}},
		}, nil)
		if err != nil || len(page.Documents) != 21 {
			t.Fatalf("rejected batch changed covering entries: %d rows, %v", len(page.Documents), err)
		}
		if _, err := svc.Get(t.Context(), ops[21].Key); !errors.Is(err, document.ErrNotFound) {
			t.Fatalf("rejected batch inserted new key: %v", err)
		}
	})
	t.Run("covering values exceed wire budget before count", func(t *testing.T) {
		space, store := indexedFixture(t, 1)
		svc := document.NewService("test", store)
		payload := strings.Repeat("x", 220<<10)
		ops := make([]document.Operation, 10)
		for i := range ops {
			ops[i] = putOrder(fmt.Sprintf("%02d", i), "open", payload)
		}
		before := space.Attempts()
		if _, err := svc.Apply(t.Context(), ops); !errors.Is(err, document.ErrResourceLimit) || space.Attempts() != before {
			t.Fatalf("wire budget was not enforced before Apply: attempts=%d, error=%v", space.Attempts()-before, err)
		}
		for _, op := range ops {
			if _, err := svc.Get(t.Context(), op.Key); !errors.Is(err, document.ErrNotFound) {
				t.Fatalf("rejected batch inserted %v: %v", op.Key, err)
			}
		}
		if _, err := svc.Apply(t.Context(), ops[:9]); err != nil {
			t.Fatalf("smaller batch within the byte budget: %v", err)
		}
	})
}

type hookedSpace struct {
	Keyspace
	read  func(context.Context, [][]byte) ([]*hitch.BatchGetResult, error)
	apply func(context.Context, *hitch.ApplyRequest) (*hitch.ApplyResponse, error)
}

func (s hookedSpace) BatchGetKeys(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
	if s.read != nil {
		return s.read(ctx, keys)
	}
	return s.Keyspace.BatchGetKeys(ctx, keys)
}

func (s hookedSpace) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	if s.apply != nil {
		return s.apply(ctx, req)
	}
	return s.Keyspace.Apply(ctx, req)
}

func TestApplyReadsHitchAfterLocalAndPeerWrites(t *testing.T) {
	space, peer := indexedFixture(t, 1)
	reads := 0
	local := openFixture(t, hookedSpace{Keyspace: space, read: func(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
		reads++
		return space.BatchGetKeys(ctx, keys)
	}})
	// Consecutive requests can reach either Server. Each must see the last
	// committed revision before its first submission.
	for i, writer := range []*Store{local, local, peer, local} {
		reads = 0
		before := space.Attempts()
		if _, err := writer.Apply(t.Context(), []document.Operation{putOrder("a", fmt.Sprint(i), "")}); err != nil {
			t.Fatal(err)
		}
		if writer == local && (reads != 1 || space.Attempts() != before+1) {
			t.Fatalf("write %d: reads=%d submissions=%d, want one of each", i, reads, space.Attempts()-before)
		}
	}
}

func TestCheckOnlyRejectsMixedReadCuts(t *testing.T) {
	ctx := t.Context()
	space, writer := indexedFixture(t, 0)
	writer.now = func() time.Time { return time.Unix(1, 0) }
	old := []document.Operation{putOrder("a", "old", ""), putOrder("b", "old", "")}
	before, err := document.NewService("test", writer).Apply(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	reader := openFixture(t, hookedSpace{Keyspace: space, read: func(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
		reads++
		if reads > 1 {
			return space.BatchGetKeys(ctx, keys)
		}
		first, err := space.BatchGetKeys(ctx, keys[:1])
		if err != nil {
			return nil, err
		}
		changed := []document.Operation{putOrder("a", "new", ""), putOrder("b", "new", "")}
		if stamp, err := document.NewService("test", writer).Apply(ctx, changed); err != nil || *stamp != *before+1 {
			t.Fatalf("intervening write: %v, %v", stamp, err)
		}
		second, err := space.BatchGetKeys(ctx, keys[1:])
		return append(first, second...), err
	}})
	// Each guard matches its observation; both could not have been true together.
	guard := []document.Operation{
		{Key: old[0].Key, Kind: document.Check, Precondition: &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: *before}},
		{Key: old[1].Key, Kind: document.Check, Precondition: &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: *before + 1}},
	}
	if _, err := document.NewService("test", reader).Apply(ctx, guard); !errors.Is(err, document.ErrConflict) || reads != 2 {
		t.Fatalf("mixed observations accepted or not rechecked: reads=%d, error=%v", reads, err)
	}
}

func TestApplyDoesNotReplayUnknownCommit(t *testing.T) {
	space, _ := indexedFixture(t, 1)
	store := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		if result, err := space.Apply(ctx, req); err != nil || result.GetApplied() == nil {
			t.Fatalf("fake commit: %v, %v", result, err)
		}
		return nil, hitch.ErrUnknownCommit
	}})
	svc := document.NewService("test", store)
	op := putOrder("order", "open", "committed")
	before := space.Attempts()
	stamp, err := svc.Apply(t.Context(), []document.Operation{op})
	if !errors.Is(err, document.ErrUnknownCommit) || stamp != nil || space.Attempts() != before+1 {
		t.Fatalf("indeterminate Apply returned %v, %v after %d attempts", stamp, err, space.Attempts()-before)
	}
	if doc, err := svc.Get(t.Context(), op.Key); err != nil || doc.GetFields()["payload"].GetStringValue() != "committed" {
		t.Fatalf("follow-up read: %v, %v", doc, err)
	}
}

func TestClockSurvivesReopenAndRefreshesUnchangedIndex(t *testing.T) {
	space, writer := indexedFixture(t, 1)
	ctx := t.Context()
	writer.now = func() time.Time { return time.Unix(10, 0) }
	first := putOrder("one", "open", "old")
	original, err := document.NewService("test", writer).Apply(ctx, []document.Operation{first})
	if err != nil {
		t.Fatal(err)
	}
	reopened := openFixture(t, space)
	reopened.now = func() time.Time { return time.Unix(0, 0) }
	svc := document.NewService("test", reopened)
	patched := putOrder("one", "open", "new")
	updated, err := svc.Apply(ctx, []document.Operation{patched})
	if err != nil || *updated != *original+1 {
		t.Fatalf("reopened clock did not advance: %v, %v", updated, err)
	}
	page, err := svc.Query(ctx, document.Query{
		Collection: "orders", Index: "status-0",
		EqualPrefix: []document.Scalar{{Type: document.StringField, String: "open"}},
	}, nil)
	if err != nil || len(page.Documents) != 1 {
		t.Fatalf("query after unchanged tuple: %d rows, %v", len(page.Documents), err)
	}
	row := page.Documents[0]
	if row.GetFields()["payload"].GetStringValue() != "new" || row.GetUpdateTime().AsTime().UnixMicro() != int64(*updated) ||
		row.GetCreateTime().AsTime().UnixMicro() != int64(*original) {
		t.Fatalf("Query returned stale or inconsistent covering record: %v", row)
	}
}

// A genuine failed guard allows another submission. A contradictory reply
// after a commit must never overwrite a peer's intervening write.
func TestApplyConflictAndMalformedDecision(t *testing.T) {
	for _, mode := range []string{"valid conflict", "invalid index", "missing revision", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			space, peer := indexedFixture(t, 1)
			peer.now = func() time.Time { return time.UnixMicro(100) }
			start, done := make(chan struct{}), make(chan error, 1)
			go func() {
				select {
				case <-t.Context().Done():
					return
				case <-start:
				}
				_, e := peer.Apply(t.Context(), []document.Operation{putOrder("a", "peer", "")})
				done <- e
			}()
			calls := 0
			local := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
				calls++
				interleave := func() {
					close(start)
					if e := <-done; e != nil {
						t.Fatal(e)
					}
				}
				if calls == 1 && mode == "valid conflict" {
					interleave()
				}
				r, e := space.Apply(ctx, req)
				if e != nil || calls != 1 || mode == "valid conflict" {
					return r, e
				}
				if r.GetApplied() == nil {
					t.Fatalf("expected real initial commit: %v", r)
				}
				interleave()
				switch mode {
				case "invalid index":
					return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_ConditionFailed{ConditionFailed: &hitch.ConditionFailed{CheckIndex: uint32(len(req.Checks))}}}, nil
				case "unknown":
					return nil, hitch.ErrUnknownCommit
				default:
					r.GetApplied().Revision = nil
					return r, nil
				}
			}})
			local.now = peer.now
			metrics := commitMetrics{}
			local.observer = metrics
			svc := document.NewService("test", local)
			op := putOrder("a", "local", "")
			stamp, err := svc.Apply(t.Context(), []document.Operation{op})
			want := "peer"
			if mode == "valid conflict" {
				want = "local"
				if calls != 2 || err != nil || stamp == nil || metrics["not_applied"] != 1 || metrics["committed"] != 1 {
					t.Fatalf("conflict: %d calls, %v %v", calls, metrics, err)
				}
			} else if calls != 1 || stamp != nil || !errors.Is(err, document.ErrUnknownCommit) || metrics["unknown"] != 1 {
				t.Fatalf("ambiguous: %d calls, %v %v", calls, metrics, err)
			}
			got, e := svc.Get(t.Context(), op.Key)
			if e != nil || got.GetFields()["status"].GetStringValue() != want || got.GetUpdateTime().AsTime().UnixMicro() != 101 {
				t.Fatalf("last write: %v %v", got, e)
			}
		})
	}
}

func TestMalformedInitializationAndDeleteMarker(t *testing.T) {
	for _, index := range []bool{false, true} {
		space := hitchtest.New()
		fault := hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
			r, e := space.Apply(ctx, req)
			if e != nil || len(r.GetApplied().GetRevision()) == 0 {
				t.Fatal("expected a physical Put", e)
			}
			if index {
				return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_ConditionFailed{ConditionFailed: &hitch.ConditionFailed{CheckIndex: uint32(len(req.Checks))}}}, nil
			}
			r.GetApplied().Revision = nil
			return r, nil
		}}
		if err := Initialize(t.Context(), fault, nil, nil); !errors.Is(err, document.ErrUnknownCommit) {
			t.Fatalf("initialization: %v", err)
		}
		op := putOrder("a", "open", "")
		projectionWrite(t, openFixture(t, space), op)
		s := openFixture(t, fault)
		if _, err := s.Apply(t.Context(), []document.Operation{{Kind: document.Delete, Key: op.Key}}); !errors.Is(err, document.ErrUnknownCommit) {
			t.Fatalf("deletion marker: %v", err)
		}
	}
}

type commitMetrics map[string]int

func (o commitMetrics) ObserveHitchCommit(_ time.Duration, outcome string) { o[outcome]++ }
func (commitMetrics) ObserveHitchReady(string, bool)                       {}
func (commitMetrics) ObserveQueryWork(int, int, int)                       {}
