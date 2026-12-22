package management

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const (
	scanConcurrency     = 8
	observationInterval = 10 * time.Second
)

func observationDelay() time.Duration {
	const spread = observationInterval / 5
	return observationInterval - spread + rand.N(2*spread)
}

func pageEnd(i, n uint32) uint32 { return min(i+256, n) }

func partitions(n uint32) []uint32 {
	ids := make([]uint32, n)
	for i := range n {
		ids[i] = i
	}
	return ids
}

// Only known temporary failures permit another control pass. An aborted
// Inspect may indicate a changed incarnation. Only the conditional write
// path can treat an abort as a competing plan and request a fresh scan.
var errRetry = errors.New("control observation deferred")

func temporary(err error) bool {
	if errors.Is(err, errRetry) {
		return true
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeResourceExhausted:
		return true
	case connect.CodeUnknown:
		return errors.Is(err, hitch.ErrUnavailable) ||
			errors.Is(err, hitch.ErrResourceExhausted) || errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
	}
	return false
}

type inspectPartition func(context.Context, uint32) (*hitch.ClusterInspectResponse, error)

// Read in parallel, join, then validate in partition order on the caller.
// Only this goroutine may pin the incarnation. A controller requires all
// results. A worker may use good slots after a temporary failure, but a
// permanent error invalidates the scan even when an earlier call timed out.
func scan(ctx context.Context, ids []uint32, n uint32, principal string, incarnation *[]byte,
	inspect inspectPartition, m *operations.Metrics) ([]*hitch.ClusterInspectResponse, error) {
	states := make([]*hitch.ClusterInspectResponse, len(ids))
	failures := make([]error, len(ids))
	observed := make([]time.Time, len(ids))
	var wg sync.WaitGroup
	for lane := range min(scanConcurrency, len(ids)) {
		wg.Go(func() {
			for j := lane; j < len(ids) && ctx.Err() == nil; j += scanConcurrency {
				states[j], failures[j] = inspect(ctx, ids[j])
				observed[j] = time.Now()
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var deferred error
	for j, state := range states {
		if err := failures[j]; err != nil {
			cause := fmt.Errorf("inspect partition %d: %w", ids[j], err)
			if !temporary(err) {
				return nil, cause
			}
			if deferred == nil {
				deferred = cause
			}
			states[j] = nil
			continue
		}
		if err := checkProjection(state, principal, n); err != nil {
			return nil, fmt.Errorf("inspect partition %d: %w", ids[j], err)
		}
		if *incarnation == nil {
			*incarnation = bytes.Clone(state.Incarnation)
		} else if !bytes.Equal(*incarnation, state.Incarnation) {
			return nil, fmt.Errorf("projection incarnation changed at partition %d", ids[j])
		}
	}
	for j, state := range states {
		if state != nil {
			m.InspectAt(ids[j], state, observed[j])
		}
	}
	return states, deferred
}
