package hitchstore

import (
	"context"
	"sync"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

// keyClaims avoids competing optimistic attempts within one Server. Hitch
// revision guards remain authoritative across Servers. The HTTP admission
// limit bounds the number of owners and waiters.
type keyClaims struct {
	mu     sync.Mutex
	owners map[document.Key]chan struct{}
}

func (c *keyClaims) acquire(ctx context.Context, ops []document.Operation) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := c.tryAcquire(ops)
		if wait == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait:
		}
	}
}

// Claim every key together or return an owner's completion signal. Holding
// no partial claims avoids deadlock for batches in opposite key orders.
func (c *keyClaims) tryAcquire(ops []document.Operation) <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, op := range ops {
		if done := c.owners[op.Key]; done != nil {
			return done
		}
	}
	done := make(chan struct{})
	for _, op := range ops {
		c.owners[op.Key] = done
	}
	return nil
}

func (c *keyClaims) release(ops []document.Operation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	done := c.owners[ops[0].Key]
	for _, op := range ops {
		delete(c.owners, op.Key)
	}
	close(done)
}
