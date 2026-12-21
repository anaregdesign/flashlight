package hosting

import (
	"context"
	"errors"
	"sync"

	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// ProjectionConfig describes one worker, independently of any Document Runtime.
type ProjectionConfig = config.Projection

// LoadProjection reads the project command's data, assignment and governor
// settings. It needs no listener or operator credentials.
func LoadProjection(lookup func(string) (string, bool)) (ProjectionConfig, error) {
	return config.LoadProjection(lookup)
}

// Projection owns the Hitch client for one static partition or managed worker.
type Projection struct {
	mu      sync.Mutex
	run     func(context.Context) error
	release func()
	cancel  context.CancelFunc
	done    chan struct{}
}

// OpenProjection uses ctx for startup only. The caller must Close the result,
// including when it never starts RunWorkers. No subscription is started here.
func OpenProjection(ctx context.Context, cfg ProjectionConfig) (*Projection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, sub, limits, metrics := config.UnpackProjection(cfg)
	if db.Keyspace == "" {
		return nil, errors.New("missing Flashlight projection configuration")
	}
	space, store, release, err := command.OpenProjectionStore(ctx, db, limits, metrics)
	if err != nil {
		return nil, err
	}
	if _, n := store.ProjectionFeed(); n == 0 || sub.Partition >= n {
		release()
		return nil, errors.New("worker requires an asynchronous projection feed with a valid partition")
	}
	run := func(ctx context.Context) error {
		if sub.Principal != "" {
			worker := hitch.Worker{Principal: sub.Principal, Consumer: sub.Consumer}
			return management.Supervise(ctx, space, store, worker, metrics)
		}
		return store.RunProjection(ctx, sub.Subscription)
	}
	return &Projection{run: run, release: release}, nil
}

// RunWorkers blocks until cancellation or a worker failure. It can be called
// once. Reopen after closing to resume from the progress held by Hitch.
func (p *Projection) RunWorkers(ctx context.Context) error {
	p.mu.Lock()
	if p.done != nil || p.release == nil {
		p.mu.Unlock()
		return errors.New("Flashlight projection already started or closed")
	}
	runCtx, cancel := context.WithCancel(ctx)
	p.cancel, p.done = cancel, make(chan struct{})
	p.mu.Unlock()
	defer close(p.done)
	defer cancel()
	return p.run(runCtx)
}

// Close cancels and joins the worker before releasing storage. It is safe
// to race Close with RunWorkers. The caller observes errors via RunWorkers.
func (p *Projection) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.release == nil {
		return nil
	}
	if p.cancel != nil {
		p.cancel()
		<-p.done
	}
	p.release()
	p.release = nil
	return nil
}
