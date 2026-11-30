package tarpstore

import (
	"time"

	"github.com/anaregdesign/tarp"
)

type Observer interface {
	ObserveApplyWait(time.Duration)
	ObserveApplyGroupStop(reason string)
	ObserveCommit(time.Duration, tarp.Outcome, int)
	ObserveStorageWriteError(error)
	ObserveStoragePhase(operation, phase string, elapsed time.Duration)
	ObserveStorageReadWork(operation string, rows int)
	ObserveApplyRecords(documents, index, metadata int)
	ObserveQueryWork(entries, documents, bytes int)
}

func accumulateElapsed(started time.Time, total *time.Duration) {
	if !started.IsZero() {
		*total += time.Since(started)
	}
}

func (s *Store) observationStart() time.Time {
	if s.observer == nil {
		return time.Time{}
	}
	return time.Now()
}

func (s *Store) observePhase(operation, phase string, started time.Time) {
	if s.observer != nil {
		s.observer.ObserveStoragePhase(operation, phase, time.Since(started))
	}
}

// observeReadIterator pauses timing while the caller handles a yielded item.
// It records one duration and one work count per iterator invocation.
func observeReadIterator[T any](s *Store, operation, phase string, yield func(T, error) bool, rows *int) (func(T, error) bool, func()) {
	if s.observer == nil {
		return yield, func() {}
	}
	started := time.Now()
	var elapsed time.Duration
	return func(value T, err error) bool {
			elapsed += time.Since(started)
			keepGoing := yield(value, err)
			started = time.Now()
			return keepGoing
		}, func() {
			s.observer.ObserveStoragePhase(operation, phase, elapsed+time.Since(started))
			s.observer.ObserveStorageReadWork(operation, *rows)
		}
}
