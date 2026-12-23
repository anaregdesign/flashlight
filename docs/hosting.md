# Hosting the Document API

[Issue #141](https://github.com/anaregdesign/flashlight/issues/141) changes the
boundary in `e77bab7`. An application can serve the same eight Document RPCs
as the Server by mounting one Handler. Before this change, only the Server
enforced admission and recorded RPC measurements.

## Glossary

The [Go glossary](../sdks/go/contract.md#glossary), [identity rules](authentication.md)
and [metric families](prometheus.md) apply here. IDs below use the shared
[Carabiner glossary](https://github.com/anaregdesign/carabiner/issues/1).

| ID | Term | Meaning | FL-HOST |
| --- | --- | --- | --- |
| G10 | hosting package | Public Go package that assembles one product without binding a listener. | 01, 06 |
| G11 | Server | Standalone Flashlight process. | 01, 05 |
| G15 | grant | Permission for a named client to use a specific route. | 02 |
| G16 | identity | Single valid URI SAN on a verified client leaf. | 02 |
| G18 | admission pool | Slots reserved for one class of requests in one Runtime. | 03, 04, 05 |
| G22 | drain | Stop accepting new RPCs and interrupt watches while admitted unary calls finish. | 04, 06 |
| G38 | readiness | Whether all registered manifests are available and the Runtime accepts work. | 06 |
| G39 | host | Process that owns the listener and controls shutdown. | 01, 02, 05, 06 |

## Requirements

**FL-HOST-01** The hosting package reads product settings through an injected
lookup. The Server uses the same parser and adds listener settings. An external
host omits the address, serving certificate and key, header size, read, header
read, idle and shutdown timeouts. Supplying any of these, even empty, fails.
Both paths apply [the same defaults and route checks](configuration.md).
A missing optional setting uses its default. An explicit empty value fails.
Choose one Hitch route and initialize each Namespace separately.

**FL-HOST-02** The host requires TLS 1.3 or later with a verified client
certificate. Accept a Document request or scrape only when the chain is
trusted by Flashlight and its identity has the route's exact grant. Reject
a matching URI signed only by another product's CA, duplicate URI SANs
and forged headers before accessing storage or disclosing metrics.
A caller without a change Group can read but cannot watch or acknowledge.

**FL-HOST-03** After caller validation and before decode, the Direct SDK
reserves one slot from the watch admission pool for `WatchChanges` or the
unary admission pool for every other Document RPC. Each defaults to 32 slots.
At capacity reject immediately with `resource_exhausted`. With one watch
slot occupied a second watch fails and a valid `AckChanges` can still succeed.
Allow at most 4 MiB per encoded message and 64 KiB extra for HTTP framing.
Local Go calls through `Runtime.NewClient` bypass HTTP admission and deadlines.

**FL-HOST-04** The unary deadline defaults to 20 seconds. Each stream write
and flush has a fresh 30-second default deadline. Idle watches can outlive
both. During drain reject new RPCs with `unavailable`. Cancel active watches
and release every admission pool slot when its request returns, including
after a failed write, timeout or cancellation.

**FL-HOST-05** Measure the actual admission pool occupancy through the final
write. HTTP measurements cover admitted known procedures including decoding.
Count a Connect invocation once on completion, including an entire stream.
Admission rejections contribute no completions. Preserve [MET-01–04](prometheus.md),
storage observations and optional Apply latency samples. The Server registers
process collectors once. The external host controls its process metrics.
Each product exposes a separate protected scrape.

**FL-HOST-06** The hosting package opens existing Namespaces before serving.
Mounting starts no listener or projection worker. The host checks readiness
under a deadline, begins drain before shutdown and waits for calls before
releasing borrowed clients. Startup failure releases acquired resources.
Close is idempotent. After reopening, an unacknowledged change can be
delivered again. Initialization, management and rebuild stay in
separate commands. Start projection explicitly as defined below.

## Hosting a projection worker

[Issue #143](https://github.com/anaregdesign/flashlight/issues/143) extends
the hosting package at `29dc467`. A host can now start a projection worker
explicitly. Opening a Document Runtime still starts none. See the
[assignment rules](managed.md) and [change delivery rules](changes.md).

| ID | Term | Meaning | FL-EVT |
| --- | --- | --- | --- |
| G17 | Group | Binding to independent change progress per partition. | 01, 02 |
| G19 | worker | Background task started independently of serving Document requests. | 01, 03 |
| G24 | trace | Ordered inputs and observations shared by Lean and Go. | 03 |
| G41 | external consumer | Temporary Go module outside the product importing its public API. | 03 |
| G42 | worker selection | Product work explicitly enabled by the host. | 04 |

**FL-EVT-01** Load registered Namespaces and one consumer with either a static
partition or a managed principal. Reject both together or neither. Validate
the existing manifest and asynchronous feed before returning a projection
handle. The host calls `RegisterWorkers` once before starting the shared Camp pool.
The standalone command calls `RunWorkers` once and owns that pool.
Each worker returns after a bounded read or one completed delivery.
Idle reads hold no active worker slot. The worker uses the reserved
Group and acts on Hitch deliveries. It acknowledges only after processing.
Keep the existing retry limits. Timers may inspect assignments, sample
metrics and delay retries. They never trigger document scans.
`Close` prevents a new run, cancels an active run and waits for it to return
before releasing the client once. Repeated calls to `Close` succeed.
Return terminal errors to the host even during drain. Keep initialization,
management and rebuild explicit.

**FL-EVT-02** Every authorized Document identity can read and write every
registered Namespace in its Runtime. A Group only selects change progress.
Check each dedicated Keyspace against the registered Namespaces before
opening storage.

**FL-EVT-03** Compare the assignment choices and each worker lifecycle
trace against the public operations. Run the external consumer against
both Hitch routes. Check pending changes after reopening, cancellation
and repeated cleanup. Verify the tagged package with a fresh Go module.

**FL-EVT-04** The host owns the worker selection. Call `LoadWorkers` to
explicitly select product work. An omitted `FLASHLIGHT_WORKLOADS` selects
projection; `ttl` requires no feed, while `projection` and `ttl,projection`
require an asynchronous feed. Reject empty, duplicate or unknown selections.
A host that selects no Flashlight workers calls neither `LoadWorkers` nor
`OpenWorkers`; opening a Runtime that serves RPCs starts no pool or product Task.
Use `WorkersConfig.Keyspaces` to check storage reservations before opening
workers, including the worker-only mode.

Apply the selection with `WithWorkers` before opening the serving Runtime.
`OpenWorkers` receives the same opened Runtime in an `all` role and `nil`
in the worker-only mode. That mode exposes no Document handler and rejects
an Apply latency output path. Register selected Tasks once before the shared
Camp pool starts. The host owns pool cancellation and join. Call
`Workers.Close` after joining the pool and before closing the serving Runtime.
Opening or closing a worker handle starts no detached loop or private pool.
In an `all` role the output path belongs to the serving Runtime; the worker
lookup need not repeat it, and an explicitly configured worker output must
match the serving path.

When a serving publisher and projection feedback are both selected,
`LinkServingSamples` binds the governor to the serving Runtime's published
buffer. A split deployment keeps the external sample file. Reject an output
publisher without a serving Runtime and selected Flashlight worker. The
standalone Server uses the same worker registration path. Each Task declares
its Camp cost as defined by the Document TTL and projection contracts.
