package tarpstore

import (
	"context"
	"errors"
	"time"

	"github.com/anaregdesign/tarp"
)

// WatchHealth fences the store if Tarp becomes unhealthy in the background.
// Call the returned function before closing the store.
func (s *Store) WatchHealth(ctx context.Context) func() {
	return s.watchHealth(ctx, func() error {
		// Tarp checks health for a nil batch without writing or reading DATA.
		return s.db.Apply(nil)
	})
}

func (s *Store) watchHealth(ctx context.Context, probe func() error) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.FenceSignal():
				return
			case <-ticker.C:
				if errors.Is(probe(), tarp.ErrUnhealthy) {
					s.fence()
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
