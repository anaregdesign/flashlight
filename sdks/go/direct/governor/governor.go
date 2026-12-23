// Package governor bounds reconciliation attempts across a worker's partitions.
package governor

import (
	"container/list"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/anaregdesign/camp/workerpool"
)

const RefreshTaskID = "flashlight/governor/sample"

// Sample is one trusted foreground Apply p95 observation.
type Sample struct {
	UnixMS int64
	P95US  uint64
}

// Config applies to a single worker or rebuild process. WorkMiB accounts for
// encoded work. It does not include decoded values, stream buffers or the heap.
type Config struct {
	Concurrency        int
	BatchKeys          int
	WorkMiB            int
	MinInterval        time.Duration
	ApplyLatencyFile   string
	ApplyLatencySource func() Sample
	ApplyBudget        time.Duration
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
	case c.ApplyLatencyFile != "" && c.ApplyLatencySource != nil:
		return errors.New("projection feedback accepts one sample source")
	case c.ApplyLatencyFile == "" && c.ApplyLatencySource == nil && c.ApplyBudget == 0:
		return nil
	case c.ApplyLatencyFile != "" && !filepath.IsAbs(c.ApplyLatencyFile):
		return errors.New("projection feedback requires an absolute Apply latency file path")
	case c.ApplyLatencyFile == "" && c.ApplyLatencySource == nil:
		return errors.New("projection feedback requires a sample source")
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
	lastRead  time.Time

	refreshPending bool
	refreshing     bool
	refreshWake    func()
	admissionWake  func()
}

// New validates one initial feedback sample without starting any reader.
func New(ctx context.Context, c Config) (*Gate, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g := &Gate{config: c}
	if c.ApplyLatencyFile != "" {
		g.sample = readSample(c.ApplyLatencyFile)
		g.lastRead = time.Now()
	} else if c.ApplyLatencySource != nil {
		g.sample = fromPublicSample(c.ApplyLatencySource())
		g.lastRead = time.Now()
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

// SetAdmissionWake connects changes to the Camp tasks that may be queued at
// the gate. It must be called before the pool starts.
func (g *Gate) SetAdmissionWake(wake func()) {
	g.mu.Lock()
	g.admissionWake = wake
	g.mu.Unlock()
}

// RefreshTask is a dormant, bounded Control task. It runs only after a queued
// admission requests a sample that is at least one second old.
func (g *Gate) RefreshTask(wake func()) (workerpool.Task, bool) {
	if g.config.ApplyLatencyFile == "" && g.config.ApplyLatencySource == nil {
		return workerpool.Task{}, false
	}
	g.mu.Lock()
	g.refreshWake = wake
	g.mu.Unlock()
	return workerpool.Task{
		ID:   RefreshTaskID,
		Path: []string{"flashlight", "control"},
		Cost: workerpool.Cost{Controls: 1, Bytes: 1 << 20},
		Step: g.refresh,
	}, true
}

func (g *Gate) refresh(ctx context.Context) workerpool.Result {
	if err := ctx.Err(); err != nil {
		return workerpool.Result{}
	}
	g.mu.Lock()
	if !g.refreshPending || g.refreshing {
		g.mu.Unlock()
		return workerpool.Result{}
	}
	due := g.lastRead.Add(time.Second)
	if now := time.Now(); now.Before(due) {
		g.mu.Unlock()
		return workerpool.Result{Next: due}
	}
	g.refreshing, g.refreshPending = true, false
	path, source := g.config.ApplyLatencyFile, g.config.ApplyLatencySource
	g.mu.Unlock()

	var next sample
	if path != "" {
		next = readSample(path)
	} else {
		next = fromPublicSample(source())
	}

	g.mu.Lock()
	g.sample, g.lastRead, g.refreshing = next, time.Now(), false
	g.wakeLocked()
	g.mu.Unlock()
	return workerpool.Result{}
}

// Admission is a FIFO request that can yield to Camp while waiting. A task
// retains the request across Step calls so later admissions cannot pass it.
type Admission struct {
	gate    *Gate
	notify  chan struct{}
	element *list.Element
	held    bool
}

func (g *Gate) NewAdmission() *Admission {
	return &Admission{gate: g, notify: make(chan struct{}, 1)}
}

// TryAcquire either returns a permit or a time to retry. When next is zero,
// the request is waiting for a release or a sample-refresh wake.
func (a *Admission) TryAcquire(ctx context.Context) (ready bool, next time.Time, err error) {
	g := a.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	if a.held {
		return true, time.Time{}, nil
	}
	if err := ctx.Err(); err != nil {
		a.removeLocked()
		g.wakeLocked()
		return false, time.Time{}, err
	}
	if a.element == nil {
		a.element = g.queue.PushBack(a)
	}
	now := time.Now()
	if a.element != g.queue.Front() {
		return false, now.Add(500 * time.Millisecond), nil
	}
	if (g.config.ApplyLatencyFile != "" || g.config.ApplyLatencySource != nil) && !now.Before(g.lastRead.Add(time.Second)) {
		if !g.refreshPending && !g.refreshing {
			g.refreshPending = true
			if g.refreshWake != nil {
				g.refreshWake()
			}
		}
		return false, time.Time{}, nil
	}
	s := g.snapshot(now)
	var wait time.Duration
	if g.running < s.Limit {
		wait = s.Interval - now.Sub(g.lastStart)
		if wait <= 0 {
			a.removeLocked()
			a.held = true
			g.running++
			g.lastStart = now
			return true, time.Time{}, nil
		}
	}
	if s.Contended && (wait == 0 || g.cooldown.Sub(now) < wait) {
		wait = g.cooldown.Sub(now)
	}
	if wait > 0 {
		return false, now.Add(wait), nil
	}
	return false, time.Time{}, nil
}

func (a *Admission) Wait(ctx context.Context, next time.Time) error {
	var timer <-chan time.Time
	if !next.IsZero() {
		delay := time.Until(next)
		if delay <= 0 {
			delay = time.Millisecond
		}
		timer = time.After(delay)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.notify:
		return nil
	case <-timer:
		return nil
	}
}

func (a *Admission) Release(conflict bool) {
	a.gate.mu.Lock()
	if !a.held {
		a.gate.mu.Unlock()
		panic("governor: release without admission")
	}
	a.held = false
	a.gate.releaseLocked(conflict)
	a.gate.mu.Unlock()
}

func (a *Admission) Cancel() {
	g := a.gate
	g.mu.Lock()
	a.removeLocked()
	if a.held {
		a.held = false
		g.releaseLocked(false)
		g.mu.Unlock()
		return
	}
	g.wakeLocked()
	g.mu.Unlock()
}

func (a *Admission) removeLocked() {
	if a.element != nil {
		a.gate.queue.Remove(a.element)
		a.element = nil
	}
}

// Acquire is the blocking API for non-Camp callers. Hosted tasks use
// TryAcquire and return to the scheduler instead of holding a reservation.
func (g *Gate) Acquire(ctx context.Context) error {
	a := g.NewAdmission()
	for {
		ready, next, err := a.TryAcquire(ctx)
		if err != nil {
			a.Cancel()
			return err
		}
		if ready {
			return nil
		}
		if err := a.Wait(ctx, next); err != nil {
			a.Cancel()
			return err
		}
	}
}

// Release returns exactly one permit. A definite conflict slows all partitions
// for one second, including the next retry on the contended key.
func (g *Gate) Release(conflict bool) {
	g.mu.Lock()
	g.releaseLocked(conflict)
	g.mu.Unlock()
}

func (g *Gate) releaseLocked(conflict bool) {
	if g.running == 0 {
		panic("governor: release without admission")
	}
	g.running--
	if conflict {
		g.cooldown = time.Now().Add(time.Second)
	}
	g.wakeLocked()
}

func (g *Gate) wakeLocked() {
	if head := g.queue.Front(); head != nil {
		a := head.Value.(*Admission)
		select {
		case a.notify <- struct{}{}:
		default:
		}
	}
	if g.admissionWake != nil {
		g.admissionWake()
	}
}

func fromPublicSample(s Sample) sample { return sample{unixMS: s.UnixMS, p95US: s.P95US} }
