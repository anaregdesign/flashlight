package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

// RunProjection owns a single partition. All progress is durable at Hitch.
// A new consumer can take over after assignment expiry.
func (s *Store) RunProjection(ctx context.Context, sub document.Subscription) error {
	if sub.Group != document.ProjectionGroup {
		return document.ErrInvalidArgument
	}
	if _, _, err := s.subscription(sub); err != nil {
		return err
	}
	backoff := time.Second
	for ctx.Err() == nil {
		d, err := s.PullChanges(ctx, sub, false)
		if err == nil {
			if d.Expired {
				return fmt.Errorf("projection offset expired at %d, oldest %d: reconcile primary records and provision a new subscription", d.Next, d.Oldest)
			}
			if len(d.Changes) > 0 {
				err = s.projectDelivery(ctx, sub, d)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		var wait time.Duration
		switch {
		case err == nil:
			backoff = time.Second
			if len(d.Changes) > 0 {
				continue
			}
			wait = 200 * time.Millisecond
		case errors.Is(err, document.ErrUnavailable), errors.Is(err, document.ErrConflict), errors.Is(err, document.ErrResourceLimit), errors.Is(err, context.DeadlineExceeded):
			slog.Warn("projection deferred", "partition", sub.Partition, "delay", backoff, "next_offset", d.Next)
			wait = backoff
			backoff = min(10*time.Second, backoff*2)
		default:
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
	return nil
}

func (s *Store) projectDelivery(ctx context.Context, sub document.Subscription, d document.Delivery) error {
	if d.Expired || len(d.Changes) == 0 || len(d.Token) != 32 {
		return document.ErrInvalidArgument
	}
	seen := make(map[document.Key]bool)
	for _, change := range d.Changes {
		if seen[change.Key] {
			continue
		}
		// Re-read the current image once for each distinct key in this batch.
		if err := s.Reconcile(ctx, change.Key); err != nil {
			return err
		}
		seen[change.Key] = true
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next, err := s.AckChanges(ctx, sub, d.Token)
	if err != nil {
		return err
	}
	if next != d.Next+uint64(len(d.Changes)) {
		return errors.New("unexpected projection acknowledgment offset")
	}
	return nil
}
