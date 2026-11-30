package tarpstore

import (
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/tarp"
)

func TestHealthWatcherFencesIdleStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &Store{fenceSignal: make(chan struct{})}
		var calls atomic.Int32
		stop := store.watchHealth(t.Context(), func() error {
			if calls.Add(1) == 1 {
				return nil
			}
			return errors.Join(tarp.ErrUnhealthy, errors.New("background failure"))
		})
		defer stop()
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := calls.Load(); got != 1 || store.Fenced() {
			t.Fatalf("healthy probe left the wrong state: calls=%d, fenced=%t", got, store.Fenced())
		}
		select {
		case <-store.FenceSignal():
		case <-time.After(2 * time.Second):
			t.Fatal("unhealthy idle store did not signal a fence")
		}
		if !store.Fenced() {
			t.Fatal("fence signal did not update readiness state")
		}
	})
}
