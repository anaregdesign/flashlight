// Package governor bounds reconciliation attempts across a worker's partitions.
package governor

import (
	"container/list"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"
)

// Config applies to a single worker or rebuild process. WorkMiB accounts for
// encoded work. It does not include decoded values, stream buffers or the heap.
type Config struct {
	Concurrency      int
	BatchKeys        int
	WorkMiB          int
	MinInterval      time.Duration
	ApplyLatencyFile string
	ApplyBudget      time.Duration
}

func DefaultConfig() Config {
	return Config{Concurrency: 4, BatchKeys: 16, WorkMiB: 80}
}

// Reserve one full serialized Apply and 1 MiB per key for primary and shadow
// images and old and new index and counter keys, even for a partial batch.
func (c Config) charge() int { return 4 + c.BatchKeys }

func (c Config) Validate() error {
	switch {
	case c.Concurrency < 1 || c.Concurrency > 4:
		return errors.New("projection concurrency must be between 1 and 4")
	case c.BatchKeys < 1 || c.BatchKeys > 16:
		return errors.New("projection batch must have between 1 and 16 keys")
	case c.WorkMiB < c.charge() || c.WorkMiB > 80:
		return errors.New("projection work budget must fit 4 MiB plus 1 MiB per batch key and cannot exceed 80 MiB")
	case c.MinInterval < 0 || c.MinInterval > time.Second:
		return errors.New("projection minimum interval must be between zero and one second")
	case c.ApplyLatencyFile == "" && c.ApplyBudget == 0:
		return nil
	case !filepath.IsAbs(c.ApplyLatencyFile):
		return errors.New("projection feedback requires an absolute Apply latency file path")
	case c.ApplyBudget < time.Microsecond || c.ApplyBudget > time.Minute || c.ApplyBudget%time.Microsecond != 0:
		return errors.New("projection feedback requires an Apply budget in whole microseconds from 1us to 1m")
	}
	return nil
}

// Snapshot describes the effective admission policy at a single instant.
// Running can exceed Limit while a newly reduced limit drains existing work.
type Snapshot struct {
	Running, Waiting, Limit, ReservedMiB int
	Interval                             time.Duration
	Signal                               string
	Contended                            bool
}

// Gate serializes admission only. Attempts hold a permit while performing I/O.
type Gate struct {
	config    Config
	mu        sync.Mutex
	queue     list.List
	running   int
	lastStart time.Time
	cooldown  time.Time
	sample    sample
}

// New starts one reader for the lifetime of ctx only when feedback is enabled.
// Until a valid sample arrives, configured feedback uses the reduced policy.
func New(ctx context.Context, c Config) (*Gate, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	g := &Gate{config: c}
	if c.ApplyLatencyFile != "" {
		go g.monitor(ctx)
	}
	return g, nil
}

func (g *Gate) BatchKeys() int { return g.config.BatchKeys }

func (g *Gate) Snapshot() Snapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.snapshot(time.Now())
}

func (g *Gate) snapshot(now time.Time) Snapshot {
	c := g.config
	s := Snapshot{
		Running: g.running, Waiting: g.queue.Len(),
		Limit:       min(c.Concurrency, c.WorkMiB/c.charge()),
		ReservedMiB: g.running * c.charge(), Interval: c.MinInterval,
		Signal: g.sample.status(c.ApplyBudget, now.UnixMilli()), Contended: now.Before(g.cooldown),
	}
	if s.Contended || (s.Signal != "healthy" && s.Signal != "disabled") {
		s.Limit = 1
		s.Interval = max(s.Interval, 10*time.Millisecond)
	}
	return s
}

// Wake only the queue head. A notification is a hint to recheck both limits
// under the mutex. Coalescing several notifications cannot lose a permit.
func (g *Gate) wake() {
	if head := g.queue.Front(); head != nil {
		select {
		case head.Value.(chan struct{}) <- struct{}{}:
		default:
		}
	}
}

// Acquire admits one attempt in FIFO order. Each retry and each child of an
// oversized batch needs its own permit. A failed Acquire holds no permit.
func (g *Gate) Acquire(ctx context.Context) error {
	wake := make(chan struct{}, 1)
	g.mu.Lock()
	entry := g.queue.PushBack(wake)
	defer func() {
		head := entry == g.queue.Front()
		g.queue.Remove(entry)
		if head {
			g.wake()
		}
		g.mu.Unlock()
	}()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var timeout <-chan time.Time
		if entry == g.queue.Front() {
			now := time.Now()
			s := g.snapshot(now)
			var wait time.Duration
			if s.Running < s.Limit {
				wait = s.Interval - now.Sub(g.lastStart)
				if wait <= 0 {
					g.running++
					g.lastStart = now
					return nil
				}
			}
			// A cooldown can end while an older attempt is still running.
			if s.Contended && (wait == 0 || g.cooldown.Sub(now) < wait) {
				wait = g.cooldown.Sub(now)
			}
			if wait > 0 {
				timeout = time.After(wait)
			}
		}
		g.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-wake:
		case <-timeout:
		}
		g.mu.Lock()
	}
}

// Release returns exactly one permit. A definite conflict slows all partitions
// for one second, including the next retry on the contended key.
func (g *Gate) Release(conflict bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running == 0 {
		panic("governor: release without admission")
	}
	g.running--
	if conflict {
		g.cooldown = time.Now().Add(time.Second)
	}
	g.wake()
}
