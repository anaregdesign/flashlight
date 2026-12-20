# Configuration

`flashlight`, `flashlight-init`, `flashlight-probe`, `flashlight-project`, `flashlight-manage` and `flashlight-rebuild` accept no command-line arguments. They read their settings from the environment. The container starts `flashlight` by default. Override the entrypoint with `/usr/local/bin/<command>` to run the [other commands](admin.md). Supply Docker options before the image name. Give container UID/GID `65532:65532` read access to mounted PEM files, and mount them read-only. Hitch stores the database. Optional latency samples and rebuild checkpoints need separate directories with suitable permissions.

## Hitch connection

`flashlight-init`, `flashlight`, `flashlight-project`, `flashlight-manage` and `flashlight-rebuild` use the same Hitch Go SDK over mTLS. [Choose the route and grant access](hitch.md) before launching each command. Direct mode must reach all advertised Store origins. Gateway mode must reach only the Gateway. Supplying both destinations or mixing data and operator credential settings in one process is an error. Unset unused settings, including empty variables.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_DATABASES` | Required for Server | Nonempty JSON array of distinct canonical Hitch Keyspace names, e.g. `["blog","sns"]`. All must be initialized. Restart all replicas to change membership. |
| `FLASHLIGHT_DATABASE` | Required for init, project, manage and rebuild | Canonical Hitch Keyspace name reserved exclusively for this Flashlight database. Grant the selected Hitch principal access. Document clients share the registered databases on the endpoint. |
| `FLASHLIGHT_HITCH_MODE` | Required | Exactly `direct` or `gateway`. |
| `FLASHLIGHT_HITCH_ENDPOINT` | Gateway only | Required HTTPS origin such as `https://gateway:8443`. Omit credentials, path, query and fragment. Unset in Direct mode. |
| `FLASHLIGHT_HITCH_SEEDS` | Direct only | Exactly three comma-separated Catalog seed Stores, each `id=https://host:port` with a distinct positive decimal ID and HTTPS origin. Use no whitespace, credentials, path, query, or fragment. |
| `FLASHLIGHT_HITCH_CA_FILE` | Required | PEM trust bundle for the selected Store or Gateway servers. |
| `FLASHLIGHT_HITCH_CERT_FILE` | Required | Data client PEM chain with URI SAN `hitch://coordinator/<name>` for Direct or `hitch://client/<name>` for Gateway. |
| `FLASHLIGHT_HITCH_KEY_FILE` | Required | Matching data client private key. |
| `FLASHLIGHT_HITCH_OPERATION_TIMEOUT` | `10s` | Time budget for Hitch unary operations and each subscription opening attempt. An established stream remains open while its context is live and the connection is healthy. |
| `FLASHLIGHT_INDEXES` | `[]` | Initializer only. JSON array of index definitions with `collection`, `name`, and `fields`, whose entries have `path` (an array of field names) and `type` (a scalar type name). Optional booleans `async` and `count` default to false. Count requires an asynchronous index. |
| `FLASHLIGHT_CHANGES` | Unset | Initializer and manager only. JSON object containing a `topic` name, `partitions` (1–256) and `collections` (1–256 distinct collection names). Enroll every asynchronously indexed collection. |

Use the initializer only on a new, empty Keyspace. The Server and workers read the immutable manifest. Neither initializer setting can change an existing Keyspace. See [index definitions](query.md#declare-indexes-at-initialization). The Hitch client loads its credentials at startup. They are separate from the reloadable inbound listener credentials.

## Projection worker

Provision the [Hitch messaging policy](changes.md#provision-the-feed) consistently on every Store before bootstrap. Topic, Group and consumer names use `[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}`. For static assignment run one `flashlight-project` per partition. For [managed assignment](managed.md) run one per worker identity and let Hitch record ownership. The worker uses the reserved Group `flashlight-projections`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_PROJECTION_PARTITION` | Static mode only | Required zero-based partition (0–255) below the manifest partition count. |
| `FLASHLIGHT_PROJECTION_CONSUMER` | Required | Worker only. Unique consumer name for this worker. Use the Pod UID for Kubernetes discovery. |
| `FLASHLIGHT_PROJECTION_PRINCIPAL` | Managed mode only | Worker principal ID, also the ID in its client certificate in Gateway mode. Required for managed workers and assignment plans. Omit the partition in this mode. |

## Projection and rebuild limits

`flashlight-project` and `flashlight-rebuild` each share one [admission gate](governor.md) across all reconciliation attempts in the process. Each retry and each subdivision needs another permit. Scan reads, subscriptions, ACKs and control operations have separate costs.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_PROJECTION_CONCURRENCY` | `4` | Maximum simultaneous attempts per process, 1–4. |
| `FLASHLIGHT_PROJECTION_BATCH_KEYS` | `16` | Maximum distinct keys per attempt, 1–16. Each worker stream admits up to four times this many events within four ranges and 256 KiB. A rebuild scans at most eight records per page. |
| `FLASHLIGHT_PROJECTION_WORK_MIB` | `80` | Encoded work budget in MiB, from `4 + FLASHLIGHT_PROJECTION_BATCH_KEYS` to 80. Each active attempt reserves that minimum, including partial batches. Allow additional memory for decoded objects, scans and transport buffers. |
| `FLASHLIGHT_PROJECTION_MIN_INTERVAL` | `0s` | Minimum time between starts across the process, from zero to `1s` inclusive. |
| `FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE` | Unset | Absolute path to a trusted foreground Apply p95 sample. Set together with the budget below. |
| `FLASHLIGHT_PROJECTION_APPLY_BUDGET` | Unset | Foreground Apply p95 threshold in whole microseconds from `1us` to `1m`. |
| `FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE` | Unset | Server only. Absolute path to publish a private p95 sample every five seconds for nonempty windows. Each window uses up to the latest 1,024 completed Apply handlers across local databases, including errors. |

For feedback from a single Server, mount a dedicated directory writable by that Server and readable by the workers under the same UID. Set `FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE=/run/flashlight/apply.json` on that Server. With the [Hitch connection](#hitch-connection) and managed worker identity already configured, this example admits at most two concurrent attempts and spaces their starts by at least 5 ms.

```sh
FLASHLIGHT_PROJECTION_CONCURRENCY=2 \
FLASHLIGHT_PROJECTION_BATCH_KEYS=8 \
FLASHLIGHT_PROJECTION_WORK_MIB=24 \
FLASHLIGHT_PROJECTION_MIN_INTERVAL=5ms \
FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE=/run/flashlight/apply.json \
FLASHLIGHT_PROJECTION_APPLY_BUDGET=20ms \
flashlight-project
```

Use one writer per file. A trusted external publisher can aggregate across Servers. With feedback enabled, a sample above budget, older than 30 seconds, missing or invalid limits new work to one attempt at a time and at least 10 ms between starts. The same limits apply for one second after a guard conflict. A longer configured interval still applies. See [sample format, timing and failure handling](governor.md#foreground-feedback).

## Rebuild checkpoints

Run `flashlight-rebuild` with the [Hitch connection](#hitch-connection) settings for a one-shot sweep. For an interrupted repair to be resumable, keep writes and workers stopped for the entire maintenance window and set both the run ID and checkpoint path from the start. See [run and resume](rebuild.md#run-and-resume).

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_REBUILD_RUN_ID` | Unset | New identifier per repair window, using the [consumer name syntax](#projection-worker). Keep it unchanged when resuming. |
| `FLASHLIGHT_REBUILD_CHECKPOINT_FILE` | Unset | Absolute path in a private persistent directory. Use an unused path for a fresh run. Grant this process permission to inspect partition zero of the reserved Group to verify cluster identity. |
| `FLASHLIGHT_REBUILD_RESUME` | `false` | Exactly `true` or `false`. Set `true` only for a matching existing checkpoint and the same uninterrupted repair window. |

Use clean absolute paths for samples and checkpoints, with no trailing slash, `.` or `..` components. Keep them separate from credentials and from each other. Checkpoints contain primary keys. A rebuild leaves the Group cursor unchanged.

## Subscription manager

`flashlight-manage` uses the [Hitch connection settings](#hitch-connection) with the two operator settings below in place of the data certificate and key. Gateway deployments must explicitly bind that operator. Supply the original `FLASHLIGHT_CHANGES` JSON. The manager checks the partition count against Hitch and trusts the operator to supply the correct Keyspace, Topic and enrolled collections. It has no Document credentials.

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_HITCH_OPERATOR_CERT_FILE` | Required | PEM chain with a `hitch://operator/<name>` URI SAN. |
| `FLASHLIGHT_HITCH_OPERATOR_KEY_FILE` | Required | Matching operator private key PEM path. |
| `FLASHLIGHT_SUBSCRIPTIONS` | Unset | External Groups to create once. Each JSON array entry has `group`, `principal`, `retention` (`protected` or `replay`), `start` (`origin`, `earliest` or `latest`) and an optional enrolled `collection`. |
| `FLASHLIGHT_PROJECTION_WORKERS` | Unset | One-shot assignment to a JSON array of up to 256 distinct consumer names. An explicit `[]` parks the Group. |
| `FLASHLIGHT_PROJECTION_SELECTOR` | Unset | Continuous reconciliation using a Kubernetes Pod label selector in the current namespace. |

Request external Group creation, assignment or both. For assignment set `FLASHLIGHT_PROJECTION_PRINCIPAL` and exactly one of the two roster settings. Without a selector the command exits after one pass. See [managed subscriptions](managed.md) for recovery, role separation and deployment examples.

## Background metrics

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_BACKGROUND_METRICS_ADDR` | Unset | Optional Prometheus listener for `flashlight-project`, `flashlight-manage` and `flashlight-rebuild`. Use a numeric loopback IP and nonzero TCP port, for example `127.0.0.1:9101`. |

The listener exposes only `GET /metrics` over local HTTP while the command runs. Use a trusted scraper in the same network namespace and choose distinct ports for processes sharing that namespace. Binding or serving failures stop the command. The Server's mTLS allowlists apply to its own listener. See [monitoring background work](operations.md#monitoring-background-work).

## Listener and TLS

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_LISTEN_ADDR` | `127.0.0.1:8080` | TCP address and port. Plaintext is allowed only on numeric loopback. |
| `FLASHLIGHT_TLS_CERT_FILE` | Unset | PEM server certificate chain. Set with the server key. |
| `FLASHLIGHT_TLS_KEY_FILE` | Unset | PEM server private key. Set with the server certificate. |
| `FLASHLIGHT_TLS_CLIENT_CA_FILE` | Unset | PEM bundle of trusted client issuers. Set with the server certificate, key, and a nonempty Document URI list to enable mTLS. |
| `FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` | `[]` | JSON array of exact certificate URI SANs authorized for the Document API. |
| `FLASHLIGHT_TLS_CHANGE_GROUPS` | `[]` | JSON array of `{"uri":"spiffe://example.internal/services/auth","group":"external"}` bindings. Requires mTLS and an allowlisted Document URI per entry. At most one Group per URI. The projection Group is reserved. |
| `FLASHLIGHT_TLS_METRICS_CLIENT_URIS` | `[]` | JSON array of exact URI SANs authorized for `/metrics`. An empty list denies scraping in mTLS mode. |
| `FLASHLIGHT_TLS_PROBE_CLIENT_URIS` | `[]` | JSON array of exact URI SANs authorized only for `/readyz` and `/livez`. |

Use mTLS and private network access for deployments. Keep the three allowlists disjoint. Document and metrics identities can also use the health routes. Server-only TLS encrypts traffic but does not authenticate callers. Flashlight checks the inbound PEM files every five seconds and applies a valid replacement to new handshakes. Restart to change file paths or URI allowlists. See [mutual TLS and rotation](mutual-tls.md).

## HTTPS readiness probe

Run `flashlight-probe` from the host or at `/usr/local/bin/flashlight-probe` inside the image. All four settings are required. Within its two-second timeout, the probe must verify the server's certificate and endpoint identity, present the configured client certificate in response to that handshake's certificate request, and receive HTTP 204 from `/readyz`. A server-only TLS listener can serve `/readyz` but cannot pass this probe. Success does not establish that the server requires certificates from other clients or verifies their issuing CA.

| Variable | Meaning |
| --- | --- |
| `FLASHLIGHT_PROBE_URL` | HTTPS URL with path `/readyz` and no credentials, query, or fragment. |
| `FLASHLIGHT_PROBE_CA_FILE` | PEM bundle of trusted Flashlight server issuers. |
| `FLASHLIGHT_PROBE_CERT_FILE` | PEM probe client certificate chain. |
| `FLASHLIGHT_PROBE_KEY_FILE` | PEM probe client private key. |

## HTTP limits and deadlines

| Variable | Default | Meaning |
| --- | --- | --- |
| `FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT` | `5s` | Time to read headers, capped by the read timeout. |
| `FLASHLIGHT_HTTP_READ_TIMEOUT` | `15s` | Time to read the entire request, including the body. |
| `FLASHLIGHT_HTTP_WRITE_TIMEOUT` | `30s` | Unary response deadline. For WatchChanges, each write and flush has this timeout. |
| `FLASHLIGHT_HTTP_IDLE_TIMEOUT` | `60s` | Idle keep-alive timeout. |
| `FLASHLIGHT_HTTP_REQUEST_TIMEOUT` | `20s` | Context deadline for admitted unary Document requests, including AckChanges. |
| `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT` | `10s` | Grace period for shutdown. Drain cancels active watches and rejects new requests. |
| `FLASHLIGHT_HTTP_MAX_IN_FLIGHT` | `32` | Per-process limit for unary RPCs and an independent limit of the same size for watches. |
| `FLASHLIGHT_HTTP_MAX_HEADER_BYTES` | `1048576` | Request-line and header limit in bytes. |

Use positive Go duration strings such as `750ms` or `15s`, and positive decimal integers for counts. HTTP settings apply only to the Server. The seven unary RPCs share one pool. `WatchChanges` uses a separate pool so long-lived streams cannot occupy the slots needed by `AckChanges`. With the defaults a Server admits up to 32 watches and 32 unary calls concurrently. A full pool returns `RESOURCE_EXHAUSTED`. Other unary traffic can still delay an ACK.

Watch requests retain the normal request-body size and read limits. An idle stream has no overall Server deadline. The Server cancels the upstream subscription on disconnect, failed writes or drain. Allow proxies to flush streaming responses and pass idle heartbeats. See [the lease and retry rules](changes.md#consume-changes). The standalone projection worker and rebuild command use the configured Hitch route. See [request and storage limits](database-design.md).
