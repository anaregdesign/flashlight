package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// Observe preparation at the Keyspace boundary, including the order of retries.
func tracePreparation(t *testing.T, space Keyspace) (*Store, func(...string)) {
	t.Helper()
	var calls []string
	store := openFixture(t, hookedSpace{Keyspace: space,
		read: func(ctx context.Context, keys [][]byte) ([]*kv.BatchGetResult, error) {
			calls = append(calls, fmt.Sprintf("read(%d)", len(keys)))
			return space.BatchGetKeys(ctx, keys)
		},
		apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
			calls = append(calls, "apply")
			return space.Apply(ctx, req)
		},
	})
	return store, func(want ...string) {
		t.Helper()
		if !slices.Equal(calls, want) {
			t.Fatalf("Hitch calls = %v, want %v", calls, want)
		}
		calls = nil
	}
}

func requirePutTime(t *testing.T, store *Store, ops ...document.Operation) document.UpdateTime {
	t.Helper()
	stamp, err := document.NewService(store).Apply(t.Context(), ops)
	if err != nil || stamp == nil {
		t.Fatalf("Apply with Put = %v, %v", stamp, err)
	}
	return *stamp
}

func TestPreparationRequiresConfirmedWritesForEveryKey(t *testing.T) {
	space, peer := indexedFixture(t, 1)
	local, expect := tracePreparation(t, space)
	a, b := putOrder("a", "open", ""), putOrder("b", "open", "")
	requirePutTime(t, local, a)
	expect("read(1)", "apply")
	requirePutTime(t, peer, b)
	if _, err := local.Get(t.Context(), b.Key); err != nil {
		t.Fatal(err)
	}
	// Neither a Get nor a successful check of b is a local write of b.
	check := document.Operation{Key: b.Key, Kind: document.Check,
		Precondition: &document.Precondition{Kind: document.ExistsCondition, Exists: true}}
	requirePutTime(t, local, a, check)
	expect("read(2)", "apply")
	requirePutTime(t, local, a, b)
	expect("read(2)", "apply")
	requirePutTime(t, local, b, a)
	expect("apply")
	requirePutTime(t, local, a, document.Operation{Key: b.Key, Kind: document.Delete})
	expect("apply")
	requirePutTime(t, local, b)
	expect("apply")
}

func TestPreparationRechecksBothStaleValuesAndFailedConditions(t *testing.T) {
	space, peer := indexedFixture(t, 1)
	local, expect := tracePreparation(t, space)
	local.now = func() time.Time { return time.UnixMicro(10) }
	peer.now = func() time.Time { return time.UnixMicro(20) }
	a := putOrder("a", "open", "initial")
	requirePutTime(t, local, a)
	expect("read(1)", "apply")
	remote := requirePutTime(t, peer, putOrder("a", "closed", "changed"))
	// A stale positive guard must force a new merge against the remote fields.
	mask, err := document.ParseFieldMask([][]string{{"payload"}})
	if err != nil {
		t.Fatal(err)
	}
	patch := putOrder("a", "ignored", "patched")
	patch.UpdateMask = &mask
	patch.Precondition = &document.Precondition{Kind: document.ExistsCondition, Exists: true}
	updated := requirePutTime(t, local, patch)
	expect("apply", "read(1)", "apply")
	page, err := document.NewService(local).Query(t.Context(), document.Query{
		Collection: "orders", Index: "status-0",
		NextRange: &document.QueryRange{Lower: &document.Scalar{Type: document.StringField, String: "a"}},
	}, nil)
	if err != nil || len(page.Documents) != 1 {
		t.Fatalf("covering rows after retry = %v, %v", page, err)
	}
	row := page.Documents[0]
	if updated != remote+1 || row.Fields["status"].GetStringValue() != "closed" ||
		row.Fields["payload"].GetStringValue() != "patched" || row.UpdateTime.AsTime().UnixMicro() != int64(updated) {
		t.Fatalf("stale covering row or timestamp = %v, %v", row, updated)
	}
	// A locally confirmed deletion cannot prove the document is still absent.
	if _, err := local.Apply(t.Context(), []document.Operation{{Key: a.Key, Kind: document.Delete}}); err != nil {
		t.Fatal(err)
	}
	expect("apply")
	recreated := requirePutTime(t, peer, a)
	if stamp := requirePutTime(t, local, patch); stamp != recreated+1 {
		t.Fatalf("update after recreation = %v, want %v", stamp, recreated+1)
	}
	expect("read(1)", "apply")
}

func TestPreparationInvalidatesAfterUncertainOrConflictingWrites(t *testing.T) {
	for _, outcome := range []error{hitch.ErrUnknownCommit, hitch.ErrTransactionConflict} {
		t.Run(outcome.Error(), func(t *testing.T) {
			space, _ := indexedFixture(t, 1)
			fault := false
			local, expect := tracePreparation(t, hookedSpace{Keyspace: space,
				apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
					if !fault {
						return space.Apply(ctx, req)
					}
					if outcome == hitch.ErrUnknownCommit {
						if result, err := space.Apply(ctx, req); err != nil || result.GetApplied() == nil {
							t.Fatalf("failed to simulate a lost commit response: %v, %v", result, err)
						}
					}
					return nil, outcome
				},
			})
			a, b := putOrder("a", "open", ""), putOrder("b", "open", "")
			requirePutTime(t, local, a, b)
			expect("read(2)", "apply")
			fault = true
			stamp, err := local.Apply(t.Context(), []document.Operation{a, b})
			if outcome == hitch.ErrUnknownCommit {
				if stamp != nil || !errors.Is(err, document.ErrUnknownCommit) {
					t.Fatalf("lost reply = %v, %v", stamp, err)
				}
				expect("apply")
			} else {
				if stamp != nil || !errors.Is(err, document.ErrConflict) {
					t.Fatalf("conflict = %v, %v", stamp, err)
				}
				expect("apply", "read(2)", "apply", "read(2)", "apply")
			}
			fault = false
			for _, op := range []document.Operation{a, b} {
				requirePutTime(t, local, op)
				expect("read(1)", "apply")
			}
		})
	}
}
