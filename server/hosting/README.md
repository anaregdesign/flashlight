# Host Flashlight in a Go process

Use `github.com/anaregdesign/flashlight/server/hosting` from Server v0.18.0
with the [hosting settings](../../docs/configuration.md) and initialized Hitch
Keyspaces. The product accepts both Hitch routes. Use a dedicated Keyspace
for each database and give the host only the corresponding data grants.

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

## Run a projection worker

Use one lookup per worker. Supply the [project settings](../../docs/configuration.md#projection-worker)
with a single `FLASHLIGHT_HITCH_KEYSPACE`, a dedicated worker certificate and
`FLASHLIGHT_PROJECTION_CONSUMER`. Choose `FLASHLIGHT_PROJECTION_PARTITION`
for a static assignment or `FLASHLIGHT_PROJECTION_PRINCIPAL` for managed
assignment. The projection settings use the same governor limits as the
command. The host owns signals and listeners. Use the standalone command
when a separate authenticated worker metrics listener is required.

```go
func project(ctx context.Context, app hosting.Config, lookup func(string) (string, bool)) error {
    cfg, err := hosting.LoadProjection(lookup)
    if err != nil {
        return err
    }
    if !slices.Contains(app.Keyspaces(), cfg.Keyspaces()[0]) {
        return errors.New("projection outside application databases")
    }
    worker, err := hosting.OpenProjection(ctx, cfg)
    if err != nil {
        return err
    }
    defer worker.Close()
    return worker.RunWorkers(ctx)
}
```

This example also imports `errors` and `slices`. Supervise the blocking
call and propagate failures to the host. Cancel its context or call
`Close` to stop and wait. Start a new projection with a fresh handle.
The worker subscribes to Hitch and acknowledges a range after the index
updates succeed. The managed supervisor still checks assignments periodically.
A worker needs an existing asynchronous index and a protected Group.
[Provision and manage](../../docs/managed.md) these separately.

## Separate applications

Each authorized Document identity has read and write access to **every**
database in that Runtime. A change Group only selects consumption progress.
For different grants create independent Runtimes with distinct Keyspaces,
Hitch credentials and inbound allowlists. Route each application to its own
handler using verified identity or a dedicated endpoint. Bind each worker
to that application's Keyspace and grant its credentials access only there.
Do not trust an application name supplied in a request header.
