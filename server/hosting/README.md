# Host Flashlight in a Go process

Use `github.com/anaregdesign/flashlight/server/hosting` from Server v0.23.0
with the [hosting settings](../../docs/configuration.md) and initialized Hitch
Keyspaces. The product accepts both Hitch routes. Use a dedicated Keyspace
for each namespace and give the host only the corresponding data grants.

```go
package example

import (
    "context"
    "net/http"
    "os"

    "github.com/anaregdesign/flashlight/server/hosting"
)

func mount(ctx context.Context, mux *http.ServeMux) (*hosting.Runtime, error) {
    cfg, err := hosting.Load(os.LookupEnv)
    if err != nil {
        return nil, err
    }
    rt, err := hosting.Open(ctx, cfg)
    if err != nil {
        return nil, err
    }
    mux.Handle(rt.Handler())
    mux.Handle("GET /metrics/flashlight", rt.Metrics())
    return rt, nil
}
```

The host must serve the mux over TLS 1.3 or later with
`tls.RequireAndVerifyClientCert`. Include the roots from `cfg.ClientCAFile()`
in the listener's client CA pool. The package checks that a verified chain
ends at a root in the Flashlight bundle, even if the listener also trusts
other products. A valid leaf needs exactly one authorized URI SAN. Restart
the hosted Runtime to change its trust snapshot. The standalone listener
retains its atomic certificate and CA rotation.

Use `cfg.Keyspaces()` to detect conflicts on a shared cluster before opening
clients. Mount the returned prefix once. Existing Remote clients keep their
base URL and all eight RPC paths. Give the separate scrape its own metrics
grant. A missing grant denies every scrape. Register Go and process collectors
only at the host. The standalone Server includes these collectors on its
own scrape.

The shared listener owns HTTP read deadlines and the unary HTTP write
deadline. Set these in the host's HTTP server. The Direct SDK applies
`FLASHLIGHT_HTTP_REQUEST_TIMEOUT` (default 20 seconds) to the admitted
unary request context. For `WatchChanges` it clears the listener's write
deadline and applies `FLASHLIGHT_HTTP_WRITE_TIMEOUT` (default 30 seconds)
afresh to each write and flush. A quiet stream can outlive both timeouts.
Keep response writers compatible with `http.ResponseController` and
`http.Flusher` so stream deadlines and flushes reach the underlying writer.

The host owns protected health routes. Call `rt.Ready(ctx)` under a deadline.
On shutdown call `rt.Drain()` before HTTP shutdown. Allow admitted unary
requests to finish, close remaining connections on timeout, then call
`rt.Close()`. This waits for active calls before releasing Hitch resources.
Opening or mounting starts no projection worker. Run initialization, projection,
management and rebuild explicitly. See the [contract](../../docs/hosting.md)
and [disposable external consumer](../../scripts/hosting/consumer_test.go).

For selected TTL or projection workloads, call `LoadWorkers` and check its
`WorkersConfig.Keyspaces()` before opening any worker-only runtime or shared
serving runtime. The returned list is independent of the configuration.

## Run a projection worker

Use `FLASHLIGHT_NAMESPACES='["flint","blog"]'`, dedicated worker credentials
and one `FLASHLIGHT_PROJECTION_CONSUMER`. Choose a static partition or
managed principal in the [project settings](../../docs/configuration.md#projection-worker).
Check `cfg.Keyspaces()` against the host's reservations before opening.
The single Hitch client and governor serve all of these Namespaces.

```go
func register(ctx context.Context, pool *workerpool.Pool, lookup func(string) (string, bool)) (*hosting.Projection, error) {
    cfg, err := hosting.LoadProjection(lookup)
    if err != nil {
        return nil, err
    }
    worker, err := hosting.OpenProjection(ctx, cfg)
    if err != nil {
        return nil, err
    }
    if err := worker.RegisterWorkers(pool); err != nil {
        worker.Close()
        return nil, err
    }
    return worker, nil
}
```

Import `github.com/anaregdesign/camp/workerpool`. Register every product on
the same pool before calling `pool.Run(ctx)`. Discard an unstarted pool if
registration fails. The host drains and joins it, then checks the result of
`worker.Close()` for an uncertain Apply during cancellation.
The independent `flashlight-project` command calls `RunWorkers(ctx)` on a new
handle and owns one pool with the same Steps. Both paths use [managed
assignments](../../docs/managed.md) and require an initialized asynchronous
feed. [All Document identities](../../docs/namespace.md) can access every
Namespace registered in the Runtime. A Group selects only change progress.
