package hitchstore

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	hitch "github.com/anaregdesign/hitch/sdk"
)

// Readiness checks the actual manifests when probed. A burst of concurrent
// probes shares one bounded check. An idle Server issues no health RPCs.
func Readiness(stores map[string]*Store) func(context.Context) bool {
	dbs := slices.Collect(maps.Values(stores))
	bad := make([]bool, len(dbs))
	gate := make(chan struct{}, 1)
	var until time.Time
	var ready bool
	return func(parent context.Context) bool {
		// Leave room for the probe's TLS handshake and response within 2s.
		ctx, cancel := context.WithTimeout(parent, 1500*time.Millisecond)
		defer cancel()
		select {
		case <-ctx.Done():
			return false
		case gate <- struct{}{}:
			defer func() { <-gate }()
		}
		if time.Now().Before(until) {
			return ready && ctx.Err() == nil
		}

		var wg sync.WaitGroup
		workers := min(8, len(dbs))
		for worker := range workers {
			wg.Go(func() {
				for i := worker; i < len(dbs); i += workers {
					s := dbs[i]
					response, err := s.space.Get(ctx, &hitch.GetRequest{Key: catalogKey})
					if parent.Err() != nil {
						return
					}
					unavailable := err != nil || !bytes.Equal(response.GetRecord().GetValue(), s.catalog)
					if space, ok := s.space.(*hitch.Keyspace); ok && s.feed != nil && !unavailable {
						_, err = layout(ctx, space, s.feed)
						unavailable = err != nil
					}
					if unavailable != bad[i] {
						bad[i] = unavailable
						if s.observer != nil {
							s.observer.ObserveHitchReady(s.space.Name(), !unavailable)
						}
						slog.Info("Hitch manifest readiness changed", "namespace", s.space.Name(), "ready", !unavailable, "error", err)
					}
				}
			})
		}
		wg.Wait()
		if parent.Err() != nil {
			return false
		}
		ready = ctx.Err() == nil && len(dbs) > 0 && !slices.Contains(bad, true)
		until = time.Now().Add(500 * time.Millisecond)
		return ready
	}
}
