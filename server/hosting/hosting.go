// Package hosting mounts Flashlight and explicitly opens its projection workers.
package hosting

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

// Config is an immutable product snapshot. Keyspaces and ClientCAFile expose
// the names the host needs to check for conflicts and configure shared mTLS.
type Config = config.Product

// Load reads product settings. Standalone listener settings must be absent.
func Load(lookup func(string) (string, bool)) (Config, error) { return config.LoadHosted(lookup) }

// Runtime owns one Document service and the Hitch client it lends to the SDK.
type Runtime struct {
	sdk                 *direct.Runtime
	path                string
	documents, metrics  http.Handler
	mu                  sync.Mutex
	workloads           config.Workloads
	namespaces          []string
	publisherPath       string
	publisherConfigured bool
	closing             bool
	active              sync.WaitGroup
	close               func()
}

// Open validates all manifests. The host must mount the returned handlers
// behind TLS 1.3+ with RequireAndVerifyClientCert and include ClientCAFile in
// the listener roots. Shared listeners are checked against this product again.
func Open(ctx context.Context, cfg Config) (*Runtime, error) {
	settings, auth, standalone, open := config.Unpack(cfg)
	if auth == nil {
		return nil, errors.New("missing Flashlight configuration")
	}
	if settings.ApplyLatencyOutput != "" && !settings.Workloads.Selected() {
		return nil, errors.New("Apply latency output requires a selected Flashlight worker")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The standalone TLS listener verifies against only the current Flashlight
	// bundle, with atomic trust rotation. A shared listener may trust other CAs.
	if !standalone {
		trust, err := httpserver.ProductTrust(cfg.ClientCAFile())
		if err != nil {
			return nil, err
		}
		auth = auth.Restrict(trust)
	}
	if open == nil {
		open = openNamespaces
	}
	spaces, release, err := open(settings)
	if err != nil {
		return nil, fmt.Errorf("open existing namespace: %w", err)
	}
	h := settings.HTTP
	sdk, err := direct.Open(ctx, direct.Config{
		Namespaces: spaces, Callers: auth.Callers(), CollectTTL: settings.Workloads.TTL,
		Limits:             direct.Limits{MaxInFlight: h.MaxInFlight, RequestTimeout: h.RequestTimeout, WriteTimeout: h.WriteTimeout},
		ApplyLatencyOutput: settings.ApplyLatencyOutput, IncludeProcessMetrics: standalone,
	})
	if err != nil {
		release()
		return nil, fmt.Errorf("open existing namespace: %w", err)
	}
	path, handler := sdk.Handler(httpserver.Caller)
	rt := &Runtime{
		sdk: sdk, path: path, metrics: auth.ProtectMetrics(sdk.Metrics()),
		workloads: settings.Workloads, namespaces: append([]string(nil), settings.Namespaces...),
		publisherPath:       settings.ApplyLatencyOutput,
		publisherConfigured: settings.ApplyLatencyOutput != "",
	}
	rt.documents = auth.ProtectDocument(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rt.begin() {
			httpserver.Unavailable(w, r)
			return
		}
		defer rt.active.Done()
		handler.ServeHTTP(w, r)
	}))
	rt.close = sync.OnceFunc(func() {
		rt.mu.Lock()
		rt.closing = true
		rt.mu.Unlock()
		rt.active.Wait()
		_ = sdk.Close()
		release()
	})
	return rt, nil
}

// Handler returns only the service prefix and its authenticated handler.
func (r *Runtime) Handler() (string, http.Handler) { return r.path, r.documents }

// Metrics returns the separately protected scrape. Mount it with GET.
func (r *Runtime) Metrics() http.Handler { return r.metrics }

func (r *Runtime) begin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return false
	}
	r.active.Add(1)
	return true
}

// Ready checks every registered namespace and rejects draining runtimes.
func (r *Runtime) Ready(ctx context.Context) bool {
	if !r.begin() {
		return false
	}
	defer r.active.Done()
	return r.sdk.Ready(ctx)
}

// Drain rejects new RPCs and interrupts watches. Allow unary calls to finish.
func (r *Runtime) Drain() { r.sdk.Drain() }

// Close cancels any remaining calls and waits before releasing storage.
// Stop serving and drain first. Multiple callers may safely close the runtime.
func (r *Runtime) Close() error { r.close(); return nil }

func openNamespaces(settings config.Server) ([]hitchstore.Keyspace, func(), error) {
	client, err := command.NewHitch(settings.Namespace)
	if err != nil {
		return nil, nil, err
	}
	spaces := make([]hitchstore.Keyspace, len(settings.Namespaces))
	for i, name := range settings.Namespaces {
		keyspace, resolveErr := sdk.NamespaceKeyspace(name)
		if resolveErr != nil {
			client.Close()
			return nil, nil, resolveErr
		}
		spaces[i], err = client.Keyspace(keyspace)
		if err != nil {
			client.Close()
			return nil, nil, fmt.Errorf("namespace %q: %w", name, err)
		}
	}
	return spaces, client.Close, nil
}
