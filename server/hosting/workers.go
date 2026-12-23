package hosting

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

// WorkersConfig is an immutable selection of Flashlight-owned workloads.
type WorkersConfig struct {
	settings   config.Server
	workloads  config.Workloads
	projection ProjectionConfig
}

// Keyspaces returns the selected storage reservations before opening workers.
func (w WorkersConfig) Keyspaces() []string {
	return config.NamespaceKeyspaces(w.settings.Namespaces)
}

// LoadWorkers is an explicit Flashlight worker selection. If
// FLASHLIGHT_WORKLOADS is omitted, the selection defaults to projection.
// Hosts that do not select Flashlight workers should not call this function.
func LoadWorkers(lookup func(string) (string, bool)) (WorkersConfig, error) {
	settings, err := config.LoadWorkerProduct(lookup)
	if err != nil {
		return WorkersConfig{}, err
	}
	workers := WorkersConfig{settings: settings, workloads: settings.Workloads}
	if workers.workloads.Projection {
		workers.projection, err = config.LoadProjectionForHosting(lookup)
		if err != nil {
			return WorkersConfig{}, err
		}
		db, _, _, _ := config.UnpackProjection(workers.projection)
		if !slices.Equal(db.Names, settings.Namespaces) {
			return WorkersConfig{}, errors.New("projection and worker Namespace selections differ")
		}
	}
	return workers, nil
}

// WithWorkers applies a worker selection before opening the serving runtime.
func WithWorkers(cfg Config, workers WorkersConfig) Config {
	return config.WithWorkloads(cfg, workers.workloads)
}

// Workers owns projection resources and, in worker-only mode, its TTL runtime.
// The host owns the Camp pool and must cancel and join it before Close.
type Workers struct {
	mu             sync.Mutex
	serving        *Runtime
	releaseServing func()
	ownedSDK       *direct.Runtime
	projection     *Projection
	release        func()
	workloads      config.Workloads
	registered     bool
	closed         bool
}

// OpenWorkers opens selected Flashlight workloads. Pass the serving Runtime
// for an "all" role, or nil for a worker-only role. Product pools and loop
// lifecycles remain owned by the host.
func OpenWorkers(ctx context.Context, serving *Runtime, cfg WorkersConfig) (*Workers, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !cfg.workloads.Selected() {
		return nil, errors.New("no Flashlight worker workloads selected")
	}
	var err error
	w := &Workers{serving: serving, workloads: cfg.workloads}
	opened := false
	defer func() {
		if !opened {
			_ = w.Close()
		}
	}()
	if serving != nil {
		if !serving.begin() {
			return nil, errors.New("serving runtime is closing")
		}
		w.releaseServing = func() { serving.active.Done() }
		serving.mu.Lock()
		matches := serving.workloads == cfg.workloads &&
			slices.Equal(serving.namespaces, cfg.settings.Namespaces) &&
			(cfg.settings.ApplyLatencyOutput == "" || serving.publisherPath == cfg.settings.ApplyLatencyOutput)
		serving.mu.Unlock()
		if !matches {
			return nil, errors.New("worker selection does not match the open serving runtime")
		}
	} else if cfg.settings.ApplyLatencyOutput != "" {
		return nil, errors.New("Apply latency publishing requires a serving runtime")
	}

	if serving == nil && cfg.workloads.TTL {
		spaces, release, err := openNamespaces(config.Server{Namespace: cfg.settings.Namespace, Namespaces: cfg.settings.Namespaces})
		if err != nil {
			return nil, err
		}
		w.release = release
		sdkRuntime, err := direct.Open(ctx, direct.Config{Namespaces: spaces, CollectTTL: true})
		if err != nil {
			return nil, fmt.Errorf("open worker Namespace: %w", err)
		}
		w.ownedSDK = sdkRuntime
	}
	if cfg.workloads.Projection {
		projectionCfg := cfg.projection
		if serving != nil && serving.publisherConfigured {
			_, _, limits, _ := config.UnpackProjection(projectionCfg)
			if limits.ApplyBudget > 0 {
				projectionCfg, err = LinkServingSamples(serving, projectionCfg)
				if err != nil {
					w.Close()
					return nil, err
				}
			}
		}
		w.projection, err = OpenProjection(ctx, projectionCfg)
		if err != nil {
			w.Close()
			return nil, err
		}
	}
	opened = true
	return w, nil
}

// RegisterWorkers lends only selected Tasks to the host's shared Camp pool.
// On error the unstarted pool must be discarded because registration is not atomic.
func (w *Workers) RegisterWorkers(pool *workerpool.Pool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if pool == nil || w.closed || w.registered {
		return errors.New("invalid pool or Flashlight workers already registered or closed")
	}
	w.registered = true
	if w.serving != nil {
		if w.workloads.TTL || w.serving.publisherConfigured {
			if err := w.serving.sdk.RegisterSelectedWorkers(pool, w.workloads.TTL, w.serving.publisherConfigured); err != nil {
				return err
			}
		}
	} else if w.ownedSDK != nil {
		if err := w.ownedSDK.RegisterSelectedWorkers(pool, w.workloads.TTL, false); err != nil {
			return err
		}
	}
	if w.projection != nil {
		return w.projection.RegisterWorkers(pool)
	}
	return nil
}

// Close joins projection work and releases worker-only storage. Stop and join
// the shared Camp pool first; the serving Runtime is closed by its host owner.
func (w *Workers) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	var errs []error
	if w.projection != nil {
		errs = append(errs, w.projection.Close())
	}
	if w.ownedSDK != nil {
		errs = append(errs, w.ownedSDK.Close())
	}
	if w.release != nil {
		w.release()
	}
	if w.releaseServing != nil {
		w.releaseServing()
	}
	return errors.Join(errs...)
}
