// Package direct executes Flashlight operations in a trusted Go process.
// It borrows initialized Hitch Keyspaces and never starts a listener or worker.
package direct

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// MaxMessageBytes is the per-message limit excluding HTTP and RPC framing.
const MaxMessageBytes = connectapi.MaxMessageBytes

// Config is supplied by the trusted host. Each caller has document access to
// the registered databases. An empty Group disables WatchChanges and AckChanges.
// Use independent runtimes and credentials for separate sets of grants.
type Config struct {
	Databases []hitchstore.Keyspace
	Callers   map[string]string
	Observer  hitchstore.Observer
}

// Runtime holds an immutable registry. The host owns all Hitch clients.
type Runtime struct {
	services connectapi.Registry
	callers  map[string]string
	ready    func(context.Context) bool
	lifetime context.Context
	stop     context.CancelFunc
}

// Open checks every existing manifest before returning a usable runtime.
// The context bounds startup. Use Close to cancel operations after startup.
func Open(ctx context.Context, cfg Config) (*Runtime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(cfg.Databases) == 0 || len(cfg.Callers) == 0 {
		return nil, errors.New("databases and callers required")
	}
	for id, group := range cfg.Callers {
		if id == "" || group != "" && (!document.ValidMessagingName(group) || group == document.ProjectionGroup) {
			return nil, errors.New("invalid caller or change group")
		}
	}
	services := make(connectapi.Registry, len(cfg.Databases))
	stores := make(map[string]*hitchstore.Store, len(cfg.Databases))
	for _, space := range cfg.Databases {
		if ks, ok := space.(*hitch.Keyspace); space == nil || ok && ks == nil {
			return nil, errors.New("missing database")
		}
		name := space.Name()
		if !hitch.ValidKeyspace(name) || services[name] != nil {
			return nil, errors.New("invalid or duplicate database")
		}
		store, err := hitchstore.Open(ctx, space, cfg.Observer)
		if err != nil {
			return nil, fmt.Errorf("database %q: %w", name, err)
		}
		services[name] = document.NewService(name, store)
		stores[name] = store
	}
	lifetime, stop := context.WithCancel(context.Background())
	return &Runtime{services: services, callers: maps.Clone(cfg.Callers), ready: hitchstore.Readiness(stores), lifetime: lifetime, stop: stop}, nil
}

// Close prevents new work and requests cancellation of outstanding calls.
// It is idempotent. Wait for callers to return before closing borrowed clients.
func (r *Runtime) Close() error { r.stop(); return nil }

// Ready checks all registered manifests under the given deadline.
func (r *Runtime) Ready(ctx context.Context) bool { return r.lifetime.Err() == nil && r.ready(ctx) }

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
// verified caller identity for each request and enforce transport admission.
// A missing resolver or an empty identity denies the call.
func (r *Runtime) Handler(identity func(context.Context) string, interceptors ...connect.Interceptor) (string, http.Handler) {
	path, next := connectapi.NewHandler(r.services, interceptors...)
	writer := connect.NewErrorWriter()
	return path, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var id string
		if identity != nil {
			id = identity(req.Context())
		}
		ctx, finish, err := r.begin(req.Context(), id)
		if err != nil {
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
