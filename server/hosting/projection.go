package hosting

import (
	"context"
	"errors"
	"sync"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

// ProjectionConfig describes projections, independently of any Document Runtime.
type ProjectionConfig = config.Projection

// LoadProjection reads the project command's data, assignment and governor
// settings. It needs no listener or operator credentials.
func LoadProjection(lookup func(string) (string, bool)) (ProjectionConfig, error) {
	return config.LoadProjection(lookup)
}

// LinkServingSamples binds feedback to the live serving runtime's latest
// published sample. Split deployments should keep the external sample file.
func LinkServingSamples(serving *Runtime, worker ProjectionConfig) (ProjectionConfig, error) {
	if serving == nil {
		return ProjectionConfig{}, errors.New("serving runtime required for in-process sample linkage")
	}
	serving.mu.Lock()
	configured, closing := serving.publisherConfigured, serving.closing
	serving.mu.Unlock()
	if !configured || closing {
		return ProjectionConfig{}, errors.New("serving runtime has no active Apply latency publisher")
	}
	return config.WithServingSampleSource(worker, serving.sdk.ServingApplyLatencySample)
}

// Projection owns the Hitch client and one governor for all registered Namespaces.
type Projection struct {
	mu          sync.Mutex
	gate        *governor.Gate
	run         func(context.Context) error
	release     func()
	cancel      context.CancelFunc
	done        chan struct{}
	borrowed    bool
	tasks       []workerpool.Task
	managed     *hitchstore.ManagedProjection
	active      sync.WaitGroup
	lifetime    context.Context
	unknownOnce sync.Once
	unknown     error
}

// OpenProjection uses ctx for startup only. The caller must Close the result,
// including when it never starts RunWorkers. No subscription is started here.
func OpenProjection(ctx context.Context, cfg ProjectionConfig) (*Projection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, sub, limits, metrics := config.UnpackProjection(cfg)
	if len(db.Names) == 0 {
		return nil, errors.New("missing Flashlight projection configuration")
	}
	client, err := command.NewHitch(db)
	if err != nil {
		return nil, err
	}
	life, stop := context.WithCancel(context.Background())
	gate, err := governor.New(life, limits)
	if err != nil {
		stop()
		client.Close()
		return nil, err
	}
	p := &Projection{lifetime: life, release: func() { client.Close() }, gate: gate}
	complete := false
	defer func() {
		if !complete {
			stop()
			p.release()
		}
	}()
	metrics.ObserveGate(gate)
	var stores []*hitchstore.Store
	for i, key := range cfg.Keyspaces() {
		space, err := client.Keyspace(key)
		if err != nil {
			return nil, err
		}
		store, err := hitchstore.Open(ctx, space, nil)
		if err != nil {
			return nil, err
		}
		store.ConfigureProjection(gate, metrics)
		_, n := store.ProjectionFeed()
		if n == 0 || sub.Partition >= n {
			return nil, errors.New("worker requires an asynchronous projection feed with a valid partition")
		}
		first, last := sub.Partition, sub.Partition+1
		if sub.Principal != "" {
			stores = append(stores, store)
			continue
		}
		if len(p.tasks)+int(last-first) > workerpool.DefaultLimits().Registrations {
			return nil, errors.New("too many Flashlight projection registrations")
		}
		for partition := first; partition < last; partition++ {
			target := sub.Subscription
			target.Partition = partition
			task, err := store.ProjectionTask(ctx, db.Names[i], target, sub.Principal)
			if err != nil {
				return nil, err
			}
			p.tasks = append(p.tasks, p.track(task))
		}
	}
	if len(stores) > 0 {
		p.managed, err = hitchstore.OpenManagedProjection(ctx, client, stores, sub.Subscription, sub.Principal)
		if err != nil {
			return nil, err
		}
	}
	p.cancel = stop
	p.run = func(ctx context.Context) error {
		pool, err := workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			return err
		}
		for _, task := range p.registrations(pool) {
			if err := pool.Register(task); err != nil {
				return err
			}
		}
		return pool.Run(ctx)
	}
	complete = true
	return p, nil
}

func (p *Projection) registrations(pool *workerpool.Pool) []workerpool.Task {
	var tasks []workerpool.Task
	if p.managed == nil {
		tasks = p.tasks
	} else {
		tasks = p.managed.Tasks(pool)
	}
	for i := range tasks {
		if tasks[i].ID != governor.RefreshTaskID {
			tasks[i] = p.track(tasks[i])
		}
	}
	if p.gate != nil {
		if task, ok := p.gate.RefreshTask(func() { _ = pool.Wake(governor.RefreshTaskID) }); ok {
			tasks = append(tasks, task)
		}
		var wakeIDs []string
		for _, task := range tasks {
			if task.ID != governor.RefreshTaskID {
				wakeIDs = append(wakeIDs, task.ID)
			}
		}
		p.gate.SetAdmissionWake(func() {
			for _, id := range wakeIDs {
				_ = pool.Wake(id)
			}
		})
	}
	return tasks
}

// Keep an uncertain Apply visible even when the host cancels its pool
// concurrently with the final Step. Read the outcome only after joining.
func (p *Projection) track(task workerpool.Task) workerpool.Task {
	step := task.Step
	task.Step = func(ctx context.Context) workerpool.Result {
		result := step(ctx)
		if errors.Is(result.Err, document.ErrUnknownCommit) {
			p.unknownOnce.Do(func() { p.unknown = result.Err })
		}
		return result
	}
	return task
}

// RegisterWorkers lends the host bounded Steps, never a pool or a steady
// reader per Namespace. Register once before Run. On registration failure
// discard the unstarted pool. The host owns drain and join.
func (p *Projection) RegisterWorkers(pool *workerpool.Pool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pool == nil || p.done != nil || p.borrowed || p.release == nil {
		return errors.New("invalid pool or projection already started or closed")
	}
	p.borrowed = true
	for _, task := range p.registrations(pool) {
		step := task.Step
		task.Step = func(ctx context.Context) workerpool.Result {
			p.mu.Lock()
			if p.release == nil {
				p.mu.Unlock()
				return workerpool.Result{}
			}
			p.active.Add(1)
			p.mu.Unlock()
			defer p.active.Done()
			child, cancel := context.WithCancel(ctx)
			defer cancel()
			detach := context.AfterFunc(p.lifetime, cancel)
			defer detach()
			return step(child)
		}
		if err := pool.Register(task); err != nil {
			return err
		}
	}
	return nil
}

// RunWorkers blocks until cancellation or a worker failure. It can be called
// once. Reopen after closing to resume from the progress held by Hitch.
func (p *Projection) RunWorkers(ctx context.Context) error {
	p.mu.Lock()
	if p.borrowed || p.done != nil || p.release == nil {
		p.mu.Unlock()
		return errors.New("Flashlight projection already started or closed")
	}
	runCtx, cancel := context.WithCancel(ctx)
	stop := p.cancel
	p.cancel, p.done = func() {
		cancel()
		if stop != nil {
			stop()
		}
	}, make(chan struct{})
	p.mu.Unlock()
	defer close(p.done)
	defer cancel()
	err := p.run(runCtx)
	if p.unknown != nil {
		return p.unknown
	}
	return err
}

// Close cancels and joins the worker before releasing storage. It is safe
// to race Close with RunWorkers. Hosts must inspect the returned error after draining a borrowed pool.
func (p *Projection) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.release == nil {
		return nil
	}
	if p.cancel != nil {
		p.cancel()
	}
	if p.done != nil {
		<-p.done
	}
	p.active.Wait()
	p.release()
	p.release = nil
	return p.unknown
}
