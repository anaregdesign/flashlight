//go:build leandiff

package hitchstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type leanDecision struct {
	Path, Tag, Result string
	Puts              bool
	Checks, Arg       int
}

func TestLeanStore(t *testing.T) {
	var cases struct {
		Keys []struct {
			Collection, ID string
			Valid          bool
		}
		Credits []struct {
			Worker, Valid    bool
			Actual, Declared int
		}
		Clocks []struct {
			Wall, Prior int64
			Assigned    *int64
		}
		Decisions []leanDecision
	}
	data, err := os.ReadFile(os.Getenv("FLASHLIGHT_LEAN_CASES"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Keys) != 274 || len(cases.Credits) != 12 || len(cases.Clocks) != 12 || len(cases.Decisions) != 26 {
		t.Fatalf("key/credit/clock/decision cases: %d/%d/%d/%d", len(cases.Keys), len(cases.Credits), len(cases.Clocks), len(cases.Decisions))
	}
	for _, k := range cases.Keys {
		key := document.Key{Collection: k.Collection, ID: k.ID}
		if key.Valid() != k.Valid {
			t.Errorf("key=%q valid=%t", key, k.Valid)
		}
	}
	for _, c := range cases.Credits {
		f, store, sub := feedFixture(t)
		sizeDelivery(t, f.page, c.Actual)
		f.page.OutstandingBytes = uint32(c.Declared)
		if _, err := store.decodeDelivery(sub, f.page, false, c.Worker); (err == nil) != c.Valid {
			t.Errorf("%+v: %v", c, err)
		}
	}
	for _, c := range cases.Clocks {
		got, err := nextTime(time.UnixMicro(c.Wall), document.UpdateTime(c.Prior))
		if c.Assigned == nil {
			if err == nil {
				t.Errorf("wall=%d prior=%d: unexpected assignment %d", c.Wall, c.Prior, got)
			}
		} else if err != nil || int64(got) != *c.Assigned {
			t.Errorf("wall=%d prior=%d: got %d, %v, want %d", c.Wall, c.Prior, got, err, *c.Assigned)
		}
	}
	for _, c := range cases.Decisions {
		checkDecision(t, c)
	}
	t.Logf("checked %d keys, %d credits, %d clocks, %d Apply decisions", len(cases.Keys), len(cases.Credits), len(cases.Clocks), len(cases.Decisions))
}

// Exercise both callers of the decision logic with real plans and simulated
// Hitch responses. Count submissions separately from the final verdict.
func checkDecision(t *testing.T, c leanDecision) {
	t.Helper()
	var space *hitchtest.Space
	op := putOrder("a", "open", "")
	switch c.Path {
	case "projection":
		var peer *Store
		space, peer = projectionFixture(t)
		if c.Puts {
			projectionWrite(t, peer, op)
		}
	case "foreground":
		space, _ = indexedFixture(t, 1)
		if !c.Puts {
			op = document.Operation{Key: op.Key, Kind: document.Check, Precondition: &document.Precondition{Kind: document.ExistsCondition}}
		}
	default:
		t.Fatalf("unknown path %q", c.Path)
	}
	attempts := 0
	store := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		attempts++
		hasPut := false
		for _, m := range req.Mutations {
			if _, yes := m.GetOperation().(*hitch.Mutation_PutValue); yes {
				hasPut = true
			}
		}
		if len(req.Checks) != c.Checks || hasPut != c.Puts {
			t.Fatalf("%+v: actual checks %d, puts %v", c, len(req.Checks), hasPut)
		}
		switch c.Tag {
		case "failed":
			return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_ConditionFailed{ConditionFailed: &hitch.ConditionFailed{CheckIndex: uint32(c.Arg)}}}, nil
		case "absent":
			return nil, nil
		case "applied":
			r, err := space.Apply(ctx, req)
			if err != nil || r.GetApplied() == nil {
				t.Fatal(err, r)
			}
			r.GetApplied().Revision = nil
			if c.Arg == 1 {
				r.GetApplied().Revision = []byte{1}
			}
			return r, nil
		default:
			t.Fatalf("unknown tag %q", c.Tag)
			return nil, nil
		}
	}})
	var err error
	if c.Path == "projection" {
		err = store.reconcileAttempt(t.Context(), []document.Key{op.Key})
	} else {
		_, err = document.NewService("test", store).Apply(t.Context(), []document.Operation{op})
	}
	result := "other"
	switch {
	case errors.Is(err, document.ErrUnknownCommit):
		result = "unknown"
	case errors.Is(err, document.ErrConflict):
		result = "retry"
	case err == nil:
		result = "success"
	}
	want := 1
	if c.Result == "retry" && c.Path == "foreground" {
		want = 3
	}
	if result != c.Result || attempts != want {
		t.Errorf("%+v: got %q (%v), %d submissions, want %d", c, result, err, attempts, want)
	}
}
