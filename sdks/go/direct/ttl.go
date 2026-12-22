package direct

import (
	"context"
	"log/slog"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
)

// Use one background slot across the Runtime. No work when no collection
// opted in. Wait between passes even when a slow pass misses a timer.
func (r *Runtime) startTTL(stores map[string]*hitchstore.Store) {
	var cursors []*hitchstore.Collector
	for _, store := range stores {
		cursors = append(cursors, store.TTLCollectors()...)
	}
	if len(cursors) == 0 {
		return
	}
	r.cleanup.Go(func() {
		ctx := r.admission.lifetime
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		for i := 0; ; i = (i + 1) % len(cursors) {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				pass, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := cursors[i].Pass(pass, 32)
				cancel()
				if err != nil && ctx.Err() == nil {
					slog.Warn("Document TTL pass interrupted", "error", err)
				}
				timer.Reset(time.Second)
			}
		}
	})
}
