package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// Hold the first submission at the SDK boundary. A waiter on a Check must
// neither read a stale value nor hold its other key while waiting.
func TestDisjointApplyProgressAndCanceledOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		space, _ := indexedFixture(t, 0)
		a, b := putOrder("a", "open", ""), putOrder("b", "open", "")
		entered, resume := make(chan struct{}), make(chan struct{})
		var reads int
		store := openFixture(t, hookedSpace{Keyspace: space,
			read: func(ctx context.Context, keys [][]byte) ([]*kv.BatchGetResult, error) {
				reads++
				return space.BatchGetKeys(ctx, keys)
			},
			apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
				if len(req.Checks) != 1 || len(req.Mutations) != 1 ||
					!bytes.Equal(req.Checks[0].Key, req.Mutations[0].Key) {
					t.Errorf("unexpected single Put footprint: %v", req)
				}
				if bytes.Equal(req.Checks[0].Key, storageKey(a.Key)) {
					close(entered)
					<-resume
				}
				return space.Apply(ctx, req)
			},
		})
		svc := document.NewService("test", store)
		submit := func(ctx context.Context, ops ...document.Operation) <-chan error {
			done := make(chan error, 1)
			go func() {
				_, err := svc.Apply(ctx, ops)
				done <- err
			}()
			return done
		}
		owner := submit(t.Context(), a)
		<-entered
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		waiter := submit(ctx, b, document.Operation{Key: a.Key, Kind: document.Check,
			Precondition: &document.Precondition{Kind: document.ExistsCondition}})
		synctest.Wait()
		if reads != 1 || len(waiter) != 0 {
			t.Errorf("overlapping Apply progressed before release, reads=%d", reads)
		}
		independent := submit(t.Context(), b)
		synctest.Wait()
		if len(independent) != 1 || space.Attempts() != 2 { // initialization + b
			t.Error("independent Apply blocked on a")
		}
		cancel()
		if err := <-waiter; !errors.Is(err, context.Canceled) {
			t.Errorf("waiting Apply: %v", err)
		}
		close(resume)
		if first, second := <-owner, <-independent; first != nil || second != nil {
			t.Fatalf("commits: %v, %v", first, second)
		}
		if len(store.claims.owners) != 0 || reads != 2 {
			t.Fatalf("leaked claims or extra reads: %v, %d", store.claims.owners, reads)
		}
	})
}

func TestReplanAfterOtherServerRecreatesDeletedKey(t *testing.T) {
	space, writer := indexedFixture(t, 1)
	ctx := t.Context()
	writer.now = func() time.Time { return time.UnixMicro(42) }
	op := putOrder("a", "old", "initial")
	first, err := writer.Apply(ctx, []document.Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	remove := document.Operation{Key: op.Key, Kind: document.Delete}
	if _, err := writer.Apply(ctx, []document.Operation{remove}); err != nil {
		t.Fatal(err)
	}
	var submissions int
	other := openFixture(t, hookedSpace{Keyspace: space,
		apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
			submissions++
			if len(req.Checks) != 1 || len(req.Checks[0].GetRevision()) == 0 {
				t.Fatalf("expected a revision guard on the physical record: %v", req)
			}
			if submissions == 1 {
				if stamp, err := writer.Apply(ctx, []document.Operation{op}); err != nil || *stamp != *first+1 {
					t.Fatalf("concurrent recreation: %v, %v", stamp, err)
				}
			}
			return space.Apply(ctx, req)
		},
	})
	other.now = func() time.Time { return time.UnixMicro(-10) }
	svc := document.NewService("test", other)
	stamp, err := svc.Apply(ctx, []document.Operation{putOrder("a", "new", "final")})
	if err != nil || *stamp != *first+2 || submissions != 2 {
		t.Fatalf("stale marker plan reused: %v, attempts=%d, err=%v", stamp, submissions, err)
	}
	page, err := svc.Query(ctx, document.Query{Collection: "orders", Index: "status-0",
		NextRange: &document.QueryRange{Lower: &document.Scalar{Type: document.StringField, String: "a"}}}, nil)
	if err != nil || len(page.Documents) != 1 || page.Documents[0].GetFields()["status"].GetStringValue() != "new" ||
		page.Documents[0].GetCreateTime().AsTime().UnixMicro() != int64(*first+1) {
		t.Fatalf("inconsistent covering rows: %v, %v", page.Documents, err)
	}
}

func TestOnlyPutTargetsConstrainTime(t *testing.T) {
	space, store := indexedFixture(t, 0)
	ctx := t.Context()
	a, b, c := putOrder("a", "", ""), putOrder("b", "", ""), putOrder("c", "", "")
	store.now = func() time.Time { return time.UnixMicro(int64(document.MaxUpdateTime)) }
	if _, err := store.Apply(ctx, []document.Operation{a}); err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return time.UnixMicro(-100) }
	if stamp, err := store.Apply(ctx, []document.Operation{b, {Kind: document.Check, Key: a.Key,
		Precondition: &document.Precondition{Kind: document.ExistsCondition, Exists: true}}}); err != nil || *stamp != -100 {
		t.Fatalf("unrelated check affected Put: %v, %v", stamp, err)
	}
	store.now = func() time.Time { return time.UnixMicro(-200) }
	if stamp, err := store.Apply(ctx, []document.Operation{c, {Kind: document.Delete, Key: a.Key}, b}); err != nil || *stamp != -99 {
		t.Fatalf("mixed batch timestamp: %v, %v", stamp, err)
	}
	before := space.Attempts()
	if _, err := store.Apply(ctx, []document.Operation{c, a}); !errors.Is(err, document.ErrResourceLimit) || space.Attempts() != before {
		t.Fatalf("exhausted marker did not reject entire batch: %v", err)
	}
	store.now = func() time.Time { t.Fatal("sampled time without a Put"); return time.Time{} }
	if stamp, err := store.Apply(ctx, []document.Operation{{Key: a.Key, Kind: document.Delete}}); err != nil || stamp != nil {
		t.Fatalf("repeated Delete: %v, %v", stamp, err)
	}
	row, err := space.Get(ctx, &kv.GetRequest{Key: storageKey(a.Key)})
	if err != nil || !bytes.Equal(row.GetRecord().GetValue(), deletionMarker(document.MaxUpdateTime)) {
		t.Fatalf("lost deletion marker: %v, %v", row, err)
	}
}

func TestDefiniteConflictBudgetReleasesClaims(t *testing.T) {
	space, _ := indexedFixture(t, 0)
	n := 0
	store := openFixture(t, hookedSpace{Keyspace: space,
		apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
			n++
			return nil, hitch.ErrTransactionConflict
		},
	})
	if _, err := store.Apply(t.Context(), []document.Operation{putOrder("a", "", "")}); !errors.Is(err, document.ErrConflict) ||
		n != 3 || len(store.claims.owners) != 0 {
		t.Fatalf("attempts=%d claims=%v err=%v", n, store.claims.owners, err)
	}
}
