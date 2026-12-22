# Flashlight Direct Go SDK

Use the [Go SDK contract](../contract.md) with a trusted Go application that may hold Hitch credentials. Install the Direct module to run the document engine inside the application. Remote clients need only [the common module](../README.md).

```sh
go get github.com/anaregdesign/flashlight/sdks/go/direct@v0.18.0
```

## Read from an initialized namespace

Open a [Hitch client](../../../docs/hitch.md) using either Hitch Direct or the Hitch Gateway. The host owns that connection. The example accepts the Keyspace `flashlight.flint` from that client. Derive it with `sdk.NamespaceKeyspace("flint")`. Initialize each fresh Keyspace once using [flashlight-init](../../../docs/admin.md) before calling `Open`.

```go
package example

import (
    "context"

    "github.com/anaregdesign/flashlight/sdks/go"
    "github.com/anaregdesign/flashlight/sdks/go/direct"
    "github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
    hitch "github.com/anaregdesign/hitch/sdk"
)

func readUser(ctx context.Context, space *hitch.Keyspace) (sdk.Document, error) {
    runtime, err := direct.Open(ctx, direct.Config{
        Namespaces: []hitchstore.Keyspace{space},
        Callers:   map[string]string{"billing": ""},
    })
    if err != nil {
        return sdk.Document{}, err
    }
    defer runtime.Close()
    client, err := runtime.NewClient("billing")
    if err != nil {
        return sdk.Document{}, err
    }
    return client.Namespace("flint").Get(ctx, sdk.Key{
        Collection: "users", ID: "001",
    }, sdk.DocumentMask{"name"})
}
```

For a long-running application, share one Runtime across calls. Each registered caller has access to every namespace in that Runtime. Its map value assigns a change Group. An empty value denies `WatchChanges` and `AckChanges`. Use separate runtimes with separate Hitch grants for mutually isolated data. The host must authenticate the caller before selecting a Client. Never pass an unverified request value to `NewClient`. A caller with direct access to the host's Hitch credentials can independently reach the Keyspace.

Remote uses `sdk.NewClient(httpClient, baseURL)`. Both routes return `*sdk.Client` and use the same transaction, mask, query and change APIs. Keep a deadline on each unary operation. After an unknown outcome, [reconcile before retrying](../../../docs/database-design.md). A lost reply can conceal a committed write.

## Serve the Document API

Use `mux.Handle(runtime.Handler(identity))` with an identity function of type `func(context.Context) string` that returns the authenticated caller from trusted middleware. An empty identity denies access. The Handler serves only `/flashlight.v1.DocumentService/`. The Handler authenticates no transport. Have the host verify mTLS, supply the caller identity and own listener deadlines, probes and shutdown. For a ready-to-mount service with the Server's exact product grants and protected metrics, see the [hosting package](../../../server/hosting).

Each Runtime shares two admission pools across its HTTP handlers. Set `Config.Limits` to change the defaults of 32 unary calls, 32 watches, 20 seconds per unary request and 30 seconds per stream write or flush. A zero field selects the default. The Handler admits verified callers before decoding. Each message is bounded at 4 MiB with a further 64 KiB HTTP framing allowance. A watch can remain idle beyond the unary deadline. An occupied watch pool does not block unary acknowledgements. In-process calls via `Runtime.NewClient` use caller deadlines and bypass HTTP admission and Connect measurements.

`Runtime.Metrics()` serves the private registry without authentication. Protect this separate route before mounting it. Set `IncludeProcessMetrics` on only one Runtime per process if the host does not collect them itself. Set `ApplyLatencyOutput` to publish Apply latency samples to a dedicated absolute path. Avoid duplicate admission and instrumentation.

## Schedule physical cleanup

Enable [Document TTL](../../../docs/document-ttl.md) at initialization
by listing the collections as the final arguments to `hitchstore.Initialize`.
Set `direct.Config.CollectTTL` to run bounded maintenance passes for
those collections. The Server and hosting package set this automatically.
Drain cancels cleanup. Close waits for the pass to return.

## Run projections and shut down

Use [flashlight-project](../../../docs/changes.md) for asynchronous indexes. To embed static or managed projection work, use [hosting.OpenProjection](../../../server/hosting#run-a-projection-worker) and register its Steps on the shared Camp pool. Opening the Document Runtime starts no projection.

Call `Runtime.Drain()` to stop admitting RPCs and cancel HTTP watches. Drain admitted unary calls, stop local calls and close each change stream. Cancel worker contexts and wait for worker functions to return. `Runtime.Close` is idempotent and cancels active calls. Wait for those callers to finish before closing borrowed Hitch clients. Recovery uses the same Hitch manifests and Group progress. An unacknowledged delivery may return after reopening.

## Verify

| Requirement | Evidence and limits |
| --- | --- |
| GO-01, GO-06 | [Module checks](../../../scripts/check-modules.sh) inspect dependency isolation and build each module with GOWORK disabled. [Release checks](../../../.github/workflows/release-go.yml) install the selected tag. |
| GO-02, GO-03 | [TestRouteOperationsAndContention, TestCallerAndShutdown and TestNoFallbackAfterLostReply](direct_test.go) exercise both routes against a deterministic Keyspace. The existing Server tests exercise all eight RPCs over mTLS. |
| GO-04 | [TestCloseInterruptsRead](direct_test.go) and [TestLiveDirect](../../../server/integration/direct_test.go) check cancellation, count reads, redelivery and ACK after reopening. The [live fixture](../../../scripts/check-hitch.sh) checks projection, rebuild and restart on three Stores in both Hitch modes. |
| GO-05 | [ClientParity](../../../formal/ClientParity.lean) and [TestClientParity](direct_test.go) cover the shared traces. The model assumes one writer. Additional Go tests exercise concurrent changes and an ambiguous commit. The model does not establish Go correctness or multi-host fault tolerance. |
