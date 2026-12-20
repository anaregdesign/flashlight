package management

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestBoundedScanKeepsPartitionOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = 256
		ids := partitions(n)
		slices.Reverse(ids)
		block := make(chan struct{})
		started := make(chan uint32, n)
		inspect := func(_ context.Context, i uint32) (*hitch.ClusterInspectResponse, error) {
			started <- i
			<-block
			state := projectionState()
			state.Partitions, state.Revision = n, uint64(i)
			return state, nil
		}
		var epoch []byte
		var states []*hitch.ClusterInspectResponse
		var err error
		go func() { states, err = scan(t.Context(), ids, n, "projector", &epoch, inspect, nil) }()
		synctest.Wait()
		if len(started) != 8 || epoch != nil {
			t.Fatalf("running=%d epoch=%s", len(started), epoch)
		}
		close(block)
		synctest.Wait()
		if err != nil || len(started) != n || len(states) != n || string(epoch) != "live" {
			t.Fatalf("invocations=%d results=%d error=%v epoch=%s", len(started), len(states), err, epoch)
		}
		for j, s := range states {
			if s.Revision != uint64(ids[j]) {
				t.Fatalf("position %d got revision %d", j, s.Revision)
			}
		}
	})
}

type faultyAdmin struct {
	*fakeAdmin
	failures map[uint32]error
}

func (a faultyAdmin) Inspect(ctx context.Context, topic *hitch.ClusterTopicPartition, group string) (*hitch.ClusterInspectResponse, error) {
	if err := a.failures[topic.Partition]; err != nil {
		return nil, err
	}
	return a.fakeAdmin.Inspect(ctx, topic, group)
}

func TestScanRequiresAllGuardsAndChecksAllErrors(t *testing.T) {
	denied := connect.NewError(connect.CodePermissionDenied, errors.New("operator access revoked"))
	for _, tc := range []struct {
		second error
		retry  bool
	}{
		{nil, true},
		{denied, false},
		{connect.NewError(connect.CodeAborted, errors.New("restore")), false},
		{connect.NewError(connect.CodeDataLoss, errors.New("malformed response")), false},
		{errors.New("unknown failure"), false},
	} {
		a := faultyAdmin{fakeAdmin: &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}},
			failures: map[uint32]error{0: context.DeadlineExceeded, 1: tc.second}}
		c := controller{admin: a, settings: settings(), metrics: operations.New()}
		err := c.assign(t.Context(), func(context.Context) ([]string, error) {
			t.Fatal("discovery ran without a complete CAS vector")
			return nil, nil
		})
		if err == nil || temporary(err) != tc.retry || !tc.retry && !errors.Is(err, tc.second) || len(a.plans) != 0 {
			t.Fatalf("second=%v result=%v plans=%d", tc.second, err, len(a.plans))
		}
	}
}

type interruptedAdmin struct {
	*fakeAdmin
	failure error
}

func (a *interruptedAdmin) Rebalance(ctx context.Context, plan hitch.RebalancePlan) ([]*hitch.ClusterControlResponse, error) {
	out, err := a.fakeAdmin.Rebalance(ctx, plan)
	if err != nil {
		a.interrupt = false
		return out, a.failure
	}
	return out, nil
}

func TestControllerRechecksPartialPlanBeforeAnotherAttempt(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeAborted, connect.CodeDeadlineExceeded, connect.CodePermissionDenied} {
		t.Run(code.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failure := connect.NewError(code, errors.New("control failure"))
				a := &interruptedAdmin{fakeAdmin: &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}, interrupt: true}, failure: failure}
				c := controller{admin: a, settings: settings(), metrics: operations.New()}
				observations := 0
				list := func(context.Context) ([]string, error) {
					observations++
					if observations > 2 {
						return readRoster(http.StatusForbidden, nil)
					}
					return []string{"a"}, nil
				}
				start := time.Now()
				err := c.reconcile(t.Context(), list)
				if code == connect.CodePermissionDenied {
					if !errors.Is(err, failure) || observations != 1 || len(a.plans) != 1 {
						t.Fatalf("permanent error retried: %v", err)
					}
					return
				}
				if err == nil || temporary(err) || len(a.plans) != 2 || observations != 3 ||
					!slices.Equal(a.plans[1].ExpectedRevisions, []uint64{1, 0}) || a.plans[1].Revision != 2 {
					t.Fatalf("observations=%d plans=%v error=%v", observations, a.plans, err)
				}
				if elapsed := time.Since(start); elapsed < 16*time.Second || elapsed > 24*time.Second {
					t.Fatalf("two delays took %v", elapsed)
				}
			})
		})
	}
}

func TestDiscoveryFailureClassification(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusBadRequest, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		names, err := readRoster(status, nil)
		if err == nil || names != nil || temporary(err) != (status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable) {
			t.Fatalf("HTTP %d names=%v error=%v", status, names, err)
		}
	}
	names, err := readRoster(http.StatusOK, strings.NewReader(`{"kind":"PodList","metadata":{"resourceVersion":"1"},"items":[]}`))
	if err != nil || len(names) != 0 {
		t.Fatalf("a valid empty observation should park: names=%v error=%v", names, err)
	}
}
