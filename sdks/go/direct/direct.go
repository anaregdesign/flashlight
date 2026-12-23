// Package direct executes Flashlight operations in a trusted Go process.
// It borrows initialized Hitch Keyspaces and never starts a listener or projection worker.
package direct

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"sync"

	"github.com/anaregdesign/camp/workerpool"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/metrics"
)

// MaxMessageBytes is the per-message limit excluding HTTP and RPC framing.
const MaxMessageBytes = connectapi.MaxMessageBytes

// Config is supplied by the trusted host. Each caller has document access to
// the registered namespaces. With no callers, Document authorization denies
// every request; worker-only hosts should not mount Handler. An empty Group
// disables WatchChanges and AckChanges.
// Use independent runtimes and credentials for separate sets of grants.
type Config struct {
	Namespaces            []hitchstore.Keyspace
	Callers               map[string]string
	Observer              hitchstore.Observer
	Limits                Limits
	ApplyLatencyOutput    string
	IncludeProcessMetrics bool
	// CollectTTL schedules cleanup for collections enabled in their manifests.
	CollectTTL bool
}

// Runtime holds an immutable registry. The host owns all Hitch clients.
type Runtime struct {
	services   connectapi.Registry
	telemetry  *metrics.Metrics
	admission  *admission
	callers    map[string]string
	collectors []*hitchstore.Collector
	collectTTL bool
	ready      func(context.Context) bool
	lifetime   context.Context
	stop       context.CancelFunc
	workerMu   sync.Mutex
	workers    bool
	closed     bool
	cleanup    sync.WaitGroup
}

// Open checks every existing manifest before returning a usable runtime.
// The context bounds startup. Use Close to cancel operations after startup.
func Open(ctx context.Context, cfg Config) (*Runtime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(cfg.Namespaces) == 0 {
		return nil, errors.New("namespaces required")
	}
	for id, group := range cfg.Callers {
		if id == "" || group != "" && (!document.ValidMessagingName(group) || group == document.ProjectionGroup) {
			return nil, errors.New("invalid caller or change group")
		}
	}
	if err := cfg.Limits.defaults(); err != nil {
		return nil, err
	}
	telemetry := metrics.New()
	if cfg.IncludeProcessMetrics {
		telemetry.IncludeProcess()
	}
	telemetry.Observer = cfg.Observer
	services := make(connectapi.Registry, len(cfg.Namespaces))
	stores := make(map[string]*hitchstore.Store, len(cfg.Namespaces))
	names := make([]string, len(cfg.Namespaces))
	seen := make(map[string]bool, len(names))
	for i, space := range cfg.Namespaces {
		name, err := hitchstore.NamespaceName(space)
		if err != nil || seen[name] {
			return nil, errors.New("invalid or duplicate namespace")
		}
		names[i], seen[name] = name, true
	}
	for i, space := range cfg.Namespaces {
		name := names[i]
		store, err := hitchstore.Open(ctx, space, telemetry)
		if err != nil {
			return nil, fmt.Errorf("namespace %q: %w", name, err)
		}
		services[name] = document.NewService(store.ListScope(), store)
		stores[name] = store
	}
	lifetime, stop := context.WithCancel(context.Background())
	if err := telemetry.ConfigureApplyLatency(cfg.ApplyLatencyOutput); err != nil {
		stop()
		return nil, err
	}
	r := &Runtime{services: services, callers: maps.Clone(cfg.Callers), ready: hitchstore.Readiness(stores),
		lifetime: lifetime, stop: stop, telemetry: telemetry, admission: newAdmission(cfg.Limits, telemetry), collectTTL: cfg.CollectTTL}
	if cfg.CollectTTL {
		for _, name := range names {
			r.collectors = append(r.collectors, stores[name].TTLCollectors()...)
		}
	}
	return r, nil
}

// Close prevents new work and requests cancellation of outstanding calls.
// It is idempotent. Wait for callers to return before closing borrowed clients.
func (r *Runtime) Close() error {
	r.Drain()
	r.workerMu.Lock()
	r.closed = true
	r.workerMu.Unlock()
	r.stop()
	r.cleanup.Wait()
	return nil
}

// RegisterWorkers lends the pool bounded TTL and Apply-latency Tasks selected
// when the Runtime was opened. Call it once before the pool starts.
func (r *Runtime) RegisterWorkers(pool *workerpool.Pool) error {
	return r.RegisterSelectedWorkers(pool, r.collectTTL, true)
}

// RegisterSelectedWorkers lends only the selected product Tasks. A serving
// host may keep TTL and sample publication independently selectable.
func (r *Runtime) RegisterSelectedWorkers(pool *workerpool.Pool, collectTTL, publishApplyLatency bool) error {
	if pool == nil {
		return errors.New("worker pool required")
	}
	r.workerMu.Lock()
	defer r.workerMu.Unlock()
	if r.closed || r.workers {
		return errors.New("Direct workers already registered or runtime closed")
	}
	r.workers = true
	var tasks []workerpool.Task
	if collectTTL && len(r.collectors) != 0 {
		tasks = append(tasks, ttlTask(r.collectors))
	}
	if publishApplyLatency {
		if task, ok := r.telemetry.ApplyLatencyTask(func() { _ = pool.Wake("flashlight/apply-latency") }); ok {
			tasks = append(tasks, task)
		}
	}
	for _, task := range tasks {
		step := task.Step
		task.Step = func(ctx context.Context) workerpool.Result {
			r.workerMu.Lock()
			if r.closed {
				r.workerMu.Unlock()
				return workerpool.Result{}
			}
			r.cleanup.Add(1)
			r.workerMu.Unlock()
			defer r.cleanup.Done()
			child, cancel := context.WithCancel(ctx)
			detach := context.AfterFunc(r.lifetime, cancel)
			defer func() { detach(); cancel() }()
			return step(child)
		}
		if err := pool.Register(task); err != nil {
			return err
		}
	}
	return nil
}

// Drain rejects new HTTP calls and cancels watches without interrupting
// admitted unary requests. The host separately stops in-process callers.
func (r *Runtime) Drain() { r.admission.stop() }

// Metrics returns an unprotected handler. Mount it behind the host's metrics grant.
func (r *Runtime) Metrics() http.Handler { return r.telemetry.Handler() }

// ServingApplyLatencySample returns the last sample atomically published by
// the registered serving worker, or an invalid zero sample before publication.
func (r *Runtime) ServingApplyLatencySample() governor.Sample {
	return r.telemetry.ServingApplyLatencySample()
}

// Ready checks all registered manifests under the given deadline.
func (r *Runtime) Ready(ctx context.Context) bool {
	return r.admission.lifetime.Err() == nil && r.ready(ctx) && r.admission.lifetime.Err() == nil
}

func (r *Runtime) authorize(id string) (string, error) {
	if r.lifetime.Err() != nil {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("runtime closed"))
	}
	group, ok := r.callers[id]
	if !ok {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("document caller not authorized"))
	}
	return group, nil
}

func (r *Runtime) begin(ctx context.Context, id string) (context.Context, func(), error) {
	group, err := r.authorize(id)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		code := connect.CodeCanceled
		if errors.Is(err, context.DeadlineExceeded) {
			code = connect.CodeDeadlineExceeded
		}
		return nil, nil, connect.NewError(code, err)
	}
	ctx, cancel := context.WithCancel(connectapi.WithGroup(ctx, group))
	stop := context.AfterFunc(r.lifetime, cancel)
	return ctx, func() { stop(); cancel() }, nil
}

// NewClient binds the authenticated principal selected by the trusted host.
// Never let an untrusted request choose its own principal.
func (r *Runtime) NewClient(id string) (*sdk.Client, error) {
	if _, err := r.authorize(id); err != nil {
		return nil, err
	}
	return sdk.NewClientWithBackend(connectapi.Bind(r.services, func(ctx context.Context) (context.Context, func(), error) {
		return r.begin(ctx, id)
	})), nil
}

// Handler serves only the DocumentService prefix. The host must supply a
// verified caller identity. Admission and telemetry run once after authorization.
// A missing resolver or an empty identity denies the call.
func (r *Runtime) Handler(identity func(context.Context) string, interceptors ...connect.Interceptor) (string, http.Handler) {
	path, rpc := connectapi.NewHandler(r.services, append([]connect.Interceptor{r.telemetry}, interceptors...)...)
	next := r.admission.handler(r.telemetry.ObserveDocumentHTTP(rpc))
	writer := connect.NewErrorWriter()
	return path, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var id string
		if identity != nil {
			id = identity(req.Context())
		}
		ctx, finish, err := r.begin(req.Context(), id)
		if err != nil {
			closeEarlyHTTP1(w, req)
			if writer.IsSupported(req) {
				_ = writer.Write(w, req, err)
			} else {
				http.Error(w, "access denied", http.StatusForbidden)
			}
			return
		}
		defer finish()
		next.ServeHTTP(w, req.WithContext(ctx))
	})
}
