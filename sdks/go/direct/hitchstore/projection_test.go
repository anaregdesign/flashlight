package hitchstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func projectionIndex(name string, fields ...string) document.IndexDefinition {
	idx := document.IndexDefinition{Collection: "orders", Name: name, Async: true, Count: true}
	for _, path := range fields {
		idx.Fields = append(idx.Fields, document.IndexField{Path: []string{path}, Type: document.StringField})
	}
	return idx
}

func projectionFixture(t *testing.T, extra ...document.IndexDefinition) (*hitchtest.Space, *Store) {
	t.Helper()
	space := hitchtest.New()
	feed := &document.ChangeFeed{Topic: "changes", Partitions: 1, Collections: []string{"orders"}}
	defs := append([]document.IndexDefinition{projectionIndex("status", "status")}, extra...)
	if err := Initialize(t.Context(), space, defs, feed); err != nil {
		t.Fatal(err)
	}
	return space, openFixture(t, space)
}

func projectionWrite(t *testing.T, s *Store, ops ...document.Operation) {
	t.Helper()
	if _, err := document.NewService("test", s).Apply(t.Context(), ops); err != nil {
		t.Fatal(err)
	}
}

func reconcile(t *testing.T, s *Store, key document.Key) {
	t.Helper()
	if err := s.Reconcile(t.Context(), key); err != nil {
		t.Fatal(err)
	}
}

func tupleQuery(index string, values ...string) document.Query {
	q := document.Query{Collection: "orders", Index: index}
	for _, value := range values {
		q.EqualPrefix = append(q.EqualPrefix, document.Scalar{Type: document.StringField, String: value})
	}
	return q
}

func checkProjection(t *testing.T, s *Store, status string, want int) []*document.Document {
	t.Helper()
	q := tupleQuery("status", status)
	n, err := s.Count(t.Context(), q)
	if err != nil || n != uint64(want) {
		t.Fatalf("count %q = %d, %v, want %d", status, n, err, want)
	}
	q.AllowEventual = true
	page, err := document.NewService("test", s).Query(t.Context(), q, nil)
	if err != nil || len(page.Documents) != want {
		t.Fatalf("covering rows %q = %v, %v, want %d", status, page.Documents, err, want)
	}
	return page.Documents
}

func TestProjectionReplacesImagesAndCountsCompleteTuples(t *testing.T) {
	space, s := projectionFixture(t, projectionIndex("pair", "status", "payload"))
	ctx := t.Context()
	a := putOrder("a", "open", "first")
	projectionWrite(t, s, a)
	if _, err := document.NewService("test", s).Query(ctx, tupleQuery("status", "open"), nil); !errors.Is(err, document.ErrIndexNotReady) {
		t.Fatalf("implicit eventual read: %v", err)
	}
	checkProjection(t, s, "open", 0)
	reconcile(t, s, a.Key)
	projectionWrite(t, s, putOrder("a", "open", "second"))
	reconcile(t, s, a.Key)
	reconcile(t, openFixture(t, space), a.Key)
	if row := checkProjection(t, s, "open", 1)[0]; row.Fields["payload"].GetStringValue() != "second" {
		t.Fatalf("unchanged tuple retained stale covering data: %v", row)
	}
	for payload, want := range map[string]uint64{"first": 0, "second": 1} {
		if got, err := s.Count(ctx, tupleQuery("pair", "open", payload)); err != nil || got != want {
			t.Fatalf("tuple %q count = %d, %v", payload, got, err)
		}
	}
	// A late delete notification observes the recreation, even if the worker
	// never saw the marker between the two live images.
	projectionWrite(t, s, document.Operation{Key: a.Key, Kind: document.Delete})
	projectionWrite(t, s, putOrder("a", "closed", "third"))
	reconcile(t, s, a.Key)
	checkProjection(t, s, "open", 0)
	checkProjection(t, s, "closed", 1)
	missing := putOrder("a", "closed", "third")
	delete(missing.Body.Fields, "status")
	projectionWrite(t, s, missing)
	reconcile(t, s, a.Key)
	checkProjection(t, s, "closed", 0)
}

func TestProjectionValidatesCountQueries(t *testing.T) {
	bad := projectionIndex("bad", "status")
	bad.Async = false
	if err := bad.Validate(); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("synchronous count: %v", err)
	}
	plain := projectionIndex("plain", "status")
	plain.Count = false
	_, s := projectionFixture(t, plain, projectionIndex("pair", "status", "payload"))
	for _, name := range []string{"plain", "missing"} {
		if _, err := s.Count(t.Context(), tupleQuery(name, "a")); !errors.Is(err, document.ErrIndexNotReady) {
			t.Fatalf("index %q: %v", name, err)
		}
	}
	for _, change := range []func(*document.Query){
		func(q *document.Query) { q.EqualPrefix = nil },
		func(q *document.Query) { q.EqualPrefix = q.EqualPrefix[:1] },
		func(q *document.Query) { q.EqualPrefix[1].Type = document.BoolField },
		func(q *document.Query) { q.NextRange = &document.QueryRange{} },
		func(q *document.Query) { q.PageToken = "next" },
		func(q *document.Query) { q.PageSize = 1 },
		func(q *document.Query) { q.AllowEventual = true },
	} {
		q := tupleQuery("pair", "a", "b")
		change(&q)
		if _, err := s.Count(t.Context(), q); !errors.Is(err, document.ErrInvalidArgument) {
			t.Fatalf("invalid query %+v: %v", q, err)
		}
	}
}

func TestProjectionRetriesConflictingPrimaryAndSharedCount(t *testing.T) {
	space, peer := projectionFixture(t)
	a, b := putOrder("a", "open", ""), putOrder("b", "closed", "")
	projectionWrite(t, peer, a, b)
	attempts := 0
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		if len(req.Publications) != 0 {
			t.Fatal("projection generated a recursive change")
		}
		attempts++
		switch attempts {
		case 1:
			projectionWrite(t, peer, putOrder("a", "closed", ""))
		case 2:
			reconcile(t, peer, b.Key)
		}
		return space.Apply(ctx, req)
	}})
	reconcile(t, worker, a.Key)
	if attempts != 3 {
		t.Fatalf("expected both stale observations to be retried, got %d attempts", attempts)
	}
	checkProjection(t, peer, "open", 0)
	checkProjection(t, peer, "closed", 2)
}

func TestProjectionValidatesMixedCutBeforeReportingUnderflow(t *testing.T) {
	space, peer := projectionFixture(t)
	a := putOrder("a", "open", "")
	projectionWrite(t, peer, a)
	reconcile(t, peer, a.Key)
	projectionWrite(t, peer, document.Operation{Key: a.Key, Kind: document.Delete})
	interleaved := false
	worker := openFixture(t, hookedSpace{Keyspace: space, read: func(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
		if !interleaved && keys[0][0] == countPrefix {
			interleaved = true
			reconcile(t, peer, a.Key)
		}
		return space.BatchGetKeys(ctx, keys)
	}})
	reconcile(t, worker, a.Key)
	if !interleaved {
		t.Fatal("did not exercise concurrent removal")
	}
	checkProjection(t, peer, "open", 0)
}

func TestProjectionUnknownCommitNeedsNewDelivery(t *testing.T) {
	space, peer := projectionFixture(t)
	a := putOrder("a", "open", "")
	projectionWrite(t, peer, a)
	attempts := 0
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		attempts++
		if got, err := space.Apply(ctx, req); err != nil || got.GetApplied() == nil {
			t.Fatalf("lost reply fixture: %v, %v", got, err)
		}
		return nil, hitch.ErrUnknownCommit
	}})
	if err := worker.Reconcile(t.Context(), a.Key); !errors.Is(err, document.ErrUnknownCommit) || attempts != 1 {
		t.Fatalf("uncertain decision: %v after %d attempts", err, attempts)
	}
	reconcile(t, openFixture(t, space), a.Key)
	checkProjection(t, peer, "open", 1)
}

func TestProjectionMalformedDecisionStopsWithoutRetryOrAck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *Store, document.Key)
		reply   func(*hitch.ApplyRequest) *hitch.ApplyResponse
	}{
		{name: "missing reply", reply: func(*hitch.ApplyRequest) *hitch.ApplyResponse { return nil }},
		{name: "missing decision", reply: func(*hitch.ApplyRequest) *hitch.ApplyResponse { return &hitch.ApplyResponse{} }},
		{name: "failed check outside request", reply: func(req *hitch.ApplyRequest) *hitch.ApplyResponse {
			return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_ConditionFailed{
				ConditionFailed: &hitch.ConditionFailed{CheckIndex: uint32(len(req.Checks))}}}
		}},
		{name: "put without revision"},
		{name: "check-only with revision", prepare: reconcile},
		{name: "delete-only with revision", prepare: func(t *testing.T, s *Store, key document.Key) {
			reconcile(t, s, key)
			projectionWrite(t, s, document.Operation{Kind: document.Delete, Key: key})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, s, sub := feedFixture(t)
				if tc.prepare != nil {
					tc.prepare(t, s, document.Key{Collection: "orders", ID: "a"})
				}
				var attempts int
				s.space = hookedSpace{Keyspace: f, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
					attempts++
					if tc.reply != nil {
						return tc.reply(req), nil
					}
					// Commit the real effects but invert the revision's presence.
					reply, err := f.Space.Apply(ctx, req)
					applied := reply.GetApplied()
					if err != nil || applied == nil {
						t.Errorf("expected an applied fixture transaction: %v, %v", reply, err)
						return reply, err
					}
					if len(applied.Revision) == 0 {
						applied.Revision = []byte{1}
					} else {
						applied.Revision = nil
					}
					return reply, nil
				}}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				f.onAck = cancel
				err := s.runProjection(ctx, sub)
				if !errors.Is(err, document.ErrUnknownCommit) || attempts != 1 || f.acks != 0 || f.opens != 1 {
					t.Fatalf("error %v, attempts %d, ACKs %d, streams %d", err, attempts, f.acks, f.opens)
				}
			})
		})
	}
}

func TestProjectionRebuildIncludesMarkersAcrossPages(t *testing.T) {
	space, s := projectionFixture(t)
	s.messages = &feedSpace{Space: space}
	var ops []document.Operation
	for i := range 12 {
		ops = append(ops, putOrder(fmt.Sprintf("order-%02d", i), "open", ""))
	}
	projectionWrite(t, s, ops...)
	if err := s.Rebuild(t.Context(), RebuildOptions{}); err != nil {
		t.Fatal(err)
	}
	checkProjection(t, s, "open", 12)
	projectionWrite(t, s, document.Operation{Key: ops[11].Key, Kind: document.Delete}, putOrder("order-00", "closed", ""))
	for range 2 {
		reopened := openFixture(t, space)
		reopened.messages = s.messages
		if err := reopened.Rebuild(t.Context(), RebuildOptions{}); err != nil {
			t.Fatal(err)
		}
		checkProjection(t, s, "open", 10)
		checkProjection(t, s, "closed", 1)
	}
}

func TestProjectionRejectsInvalidCountWithoutPartialWrites(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial bool
		value   []byte
	}{
		{"underflow", true, nil},
		{"overflow", false, binary.BigEndian.AppendUint64(nil, math.MaxUint64)},
		{"zero record", false, make([]byte, 8)},
		{"truncated", false, []byte{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			space, s := projectionFixture(t)
			a := putOrder("a", "open", "")
			projectionWrite(t, s, a)
			if tc.initial {
				reconcile(t, s, a.Key)
				projectionWrite(t, s, document.Operation{Key: a.Key, Kind: document.Delete})
			}
			entry, err := s.indexes["orders"]["status"].entryKey(a.Body, a.Key.ID)
			if err != nil {
				t.Fatal(err)
			}
			key := countKey(entry, a.Key.ID)
			change := hitch.DeleteMutation(key)
			if tc.value != nil {
				change = hitch.PutMutation(key, tc.value)
			}
			if _, err := space.Apply(t.Context(), &hitch.ApplyRequest{Keyspace: space.Name(), Mutations: []*hitch.Mutation{change}}); err != nil {
				t.Fatal(err)
			}
			if err := s.Reconcile(t.Context(), a.Key); err == nil {
				t.Fatal("invalid count accepted")
			}
			got, err := space.Get(t.Context(), &hitch.GetRequest{Key: entry})
			if err != nil || (got.GetRecord() != nil) != tc.initial {
				t.Fatalf("covering row changed on invalid count: %v, %v", got, err)
			}
		})
	}
}

func TestProjectionLargestSupportedIndexFanout(t *testing.T) {
	var indexes []document.IndexDefinition
	for i := 1; i < document.MaxIndexes; i++ {
		indexes = append(indexes, projectionIndex(fmt.Sprintf("status-%d", i), "status"))
	}
	_, s := projectionFixture(t, indexes...)
	payload := strings.Repeat("x", document.MaxBodyBytes-2048)
	for _, status := range []string{"open", "closed"} {
		a := putOrder("a", status, payload)
		projectionWrite(t, s, a)
		reconcile(t, s, a.Key)
	}
	checkProjection(t, s, "open", 0)
	checkProjection(t, s, "closed", 1)
}
