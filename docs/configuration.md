# Configuration

`flashlight`, `flashlight-init`, `flashlight-probe`, `flashlight-project`, `flashlight-manage` and `flashlight-rebuild` accept no command-line arguments. They read their settings from the environment. The container starts `flashlight` by default. Override the entrypoint with `/usr/local/bin/<command>` to run the [other commands](admin.md). Supply Docker options before the image name. Give container UID/GID `65532:65532` read access to mounted PEM files, and mount them read-only. Hitch stores the database. Optional latency samples and rebuild checkpoints need separate directories with suitable permissions.

## Upgrade to v0.16.0

1. Issue each client a certificate with exactly one URI SAN. For each listener, mount its server certificate chain, matching private key and client CA bundle. Configure the existing URI allowlists for the roles you need. See the [local mTLS example](mutual-tls.md#local-development).
2. Move clients, probes and scrapers to HTTPS with TLS 1.3 and a client key pair. Configure server CA and endpoint verification. The [Go SDK](mutual-tls.md#go-sdk) accepts a configured HTTP client.
3. Update each Server and any enabled [background listener](#background-metrics). Plain HTTP and server-only TLS are no longer available, including on loopback. Disable background listeners until the scraper and credentials are ready. Confirm readiness with an authorized probe and check the metrics scrape separately.

## Upgrade to v0.15.0

Rename `FLASHLIGHT_DATABASE` to `FLASHLIGHT_HITCH_KEYSPACE` for single-database commands and `FLASHLIGHT_BACKGROUND_METRICS_ADDR` to `FLASHLIGHT_METRICS_LISTEN_ADDR` for background metrics. The Server still reads the plural `FLASHLIGHT_DATABASES`. No aliases are accepted. Preserve the Keyspace names, update all affected commands and remove the old settings. Use canonical decimal ports for Hitch origins, such as `443`. Set the Server listener port to a number from 1 to 65535. Service names, port zero and whitespace are invalid. If rolling back, restore the corresponding configuration with the previous image.

## Environment variables

The [environment contract](environment.md) defines presence, default and route selection rules. The [schema](../server/internal/config/schema.go) lists every setting. Server means `flashlight`. The `hosting` scope is the input to [hosting.Load](../server/hosting). It rejects listener address, serving certificate and key, read, header read, idle and shutdown timeouts and maximum header bytes, even if set to an empty value. Other scopes use the suffix of the command name, such as `init` for `flashlight-init`. Variables outside the command's scope are ignored except where explicitly forbidden. An empty value is present and invalid. Sensitive file settings take paths to mounted files. Keep key material out of the environment. The Server always has a listener. For project, manage and rebuild, the inbound TLS settings apply only when `FLASHLIGHT_METRICS_LISTEN_ADDR` is set.

<!-- schema:start -->

<!-- Generated from server/internal/config/schema.go. Run go generate ./server/internal/config. -->

| Variable | Meaning | Scope | Requirement | Format | Default | Example | Sensitive |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `FLASHLIGHT_DATABASES` | Distinct initialized databases served by this endpoint | Server, hosting | required | nonempty JSON array of Keyspace names | — | `["blog","sns"]` | false |
| `FLASHLIGHT_HITCH_KEYSPACE` | Dedicated Hitch Keyspace for one database | init, project, manage, rebuild | required | canonical Keyspace name | — | `blog` | false |
| `FLASHLIGHT_HITCH_MODE` | Hitch connection mode | Server, hosting, init, project, manage, rebuild | required | direct or gateway | — | `direct` | false |
| `FLASHLIGHT_HITCH_SEEDS` | Three distinct Hitch Catalog voter IDs and origins | Server, hosting, init, project, manage, rebuild | required in Direct, forbidden in Gateway | comma-separated id=https://host:port | — | `1=https://a:8443,2=https://b:8443,3=https://c:8443` | false |
| `FLASHLIGHT_HITCH_ENDPOINT` | Hitch Gateway origin | Server, hosting, init, project, manage, rebuild | required in Gateway, forbidden in Direct | HTTPS origin | — | `https://gateway:8443` | false |
| `FLASHLIGHT_HITCH_CA_FILE` | CA bundle for the selected Hitch servers | Server, hosting, init, project, manage, rebuild | required | PEM file path | — | `/hitch/ca.pem` | false |
| `FLASHLIGHT_HITCH_CERT_FILE` | Hitch data client certificate chain, forbidden for manage | Server, hosting, init, project, rebuild | required | PEM file path | — | `/hitch/client.pem` | false |
| `FLASHLIGHT_HITCH_KEY_FILE` | Hitch data client private key, forbidden for manage | Server, hosting, init, project, rebuild | required | PEM file path | — | `/hitch/client.key` | true |
| `FLASHLIGHT_HITCH_OPERATOR_CERT_FILE` | Hitch operator certificate chain, forbidden for data clients | manage | required | PEM file path | — | `/hitch/operator.pem` | false |
| `FLASHLIGHT_HITCH_OPERATOR_KEY_FILE` | Hitch operator private key, forbidden for data clients | manage | required | PEM file path | — | `/hitch/operator.key` | true |
| `FLASHLIGHT_HITCH_OPERATION_TIMEOUT` | Deadline for each Hitch operation or subscription opening attempt | Server, hosting, init, project, manage, rebuild | optional | positive Go duration | `10s` | `5s` | false |
| `FLASHLIGHT_INDEXES` | Secondary index definitions installed at Keyspace initialization | init | optional | JSON array of index definitions | — | `[{"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]}]` | false |
| `FLASHLIGHT_CHANGES` | Immutable change feed for selected collections | init, manage | required for manage, optional for init | JSON object | — | `{"topic":"events","partitions":4,"collections":["orders"]}` | false |
| `FLASHLIGHT_LISTEN_ADDR` | HTTPS listener address with mandatory mTLS | Server | optional | host:port (1–65535) | `127.0.0.1:8080` | `127.0.0.1:8080` | false |
| `FLASHLIGHT_TLS_CERT_FILE` | Server certificate chain for enabled listeners | Server, project, manage, rebuild | required | PEM file path | — | `/tls/server.pem` | false |
| `FLASHLIGHT_TLS_KEY_FILE` | Server private key for enabled listeners | Server, project, manage, rebuild | required | PEM file path | — | `/tls/server.key` | true |
| `FLASHLIGHT_TLS_CLIENT_CA_FILE` | Client CA bundle for enabled listeners | Server, project, manage, rebuild, hosting | required | PEM file path | — | `/tls/clients.pem` | false |
| `FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` | Nonempty grant list of exact Document client URI SANs | Server, hosting | required | JSON array of URIs | — | `["spiffe://apps/api"]` | false |
| `FLASHLIGHT_TLS_METRICS_CLIENT_URIS` | Metrics client URI SANs for enabled listeners, deny all if omitted | Server, project, manage, rebuild, hosting | optional | JSON array of URIs | — | `["spiffe://apps/metrics"]` | false |
| `FLASHLIGHT_TLS_PROBE_CLIENT_URIS` | Exact certificate URI SANs authorized only for health probes | Server, hosting | optional | JSON array of URIs | — | `["spiffe://apps/probe"]` | false |
| `FLASHLIGHT_TLS_CHANGE_GROUPS` | Change Group assignments for verified Document client URI SANs | Server, hosting | optional | JSON array of bindings | — | `[{"uri":"spiffe://apps/api","group":"billing"}]` | false |
| `FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT` | Time to read headers, capped by the read timeout | Server | optional | positive Go duration | `5s` | `750ms` | false |
| `FLASHLIGHT_HTTP_READ_TIMEOUT` | Time to read an HTTP request including the body | Server | optional | positive Go duration | `15s` | `10s` | false |
| `FLASHLIGHT_HTTP_WRITE_TIMEOUT` | Deadline for each stream write and flush. Also sets the unary HTTP write deadline on the standalone Server only | Server, hosting | optional | positive Go duration | `30s` | `20s` | false |
| `FLASHLIGHT_HTTP_IDLE_TIMEOUT` | Idle keep-alive timeout | Server | optional | positive Go duration | `1m0s` | `30s` | false |
| `FLASHLIGHT_HTTP_REQUEST_TIMEOUT` | Deadline for each admitted unary Document request | Server, hosting | optional | positive Go duration | `20s` | `5s` | false |
| `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT` | Grace period for admitted requests during drain | Server | optional | positive Go duration | `10s` | `15s` | false |
| `FLASHLIGHT_HTTP_MAX_IN_FLIGHT` | Concurrency limit for each of the separate unary and watch pools | Server, hosting | optional | positive decimal integer | `32` | `16` | false |
| `FLASHLIGHT_HTTP_MAX_HEADER_BYTES` | Request line and header limit in bytes | Server | optional | decimal integer 1–2147483647 | `1048576` | `8192` | false |
| `FLASHLIGHT_PROBE_URL` | Readiness endpoint | probe | required | HTTPS URL ending in /readyz | — | `https://server:8080/readyz` | false |
| `FLASHLIGHT_PROBE_CA_FILE` | CA bundle for verifying the Server certificate | probe | required | PEM file path | — | `/probe/ca.pem` | false |
| `FLASHLIGHT_PROBE_CERT_FILE` | Probe client certificate chain | probe | required | PEM file path | — | `/probe/client.pem` | false |
| `FLASHLIGHT_PROBE_KEY_FILE` | Probe client private key | probe | required | PEM file path | — | `/probe/client.key` | true |
| `FLASHLIGHT_PROJECTION_CONSUMER` | Unique consumer name for this worker | project | required | messaging name | — | `worker-1` | false |
| `FLASHLIGHT_PROJECTION_PARTITION` | Zero-based partition, forbidden when a principal is set | project (static) | required | decimal integer 0–255 | — | `0` | false |
| `FLASHLIGHT_PROJECTION_PRINCIPAL` | Worker principal ID for managed projection assignments | project, manage | required for managed assignments | Hitch principal ID | — | `projector` | false |
| `FLASHLIGHT_PROJECTION_WORKERS` | Explicit worker roster for one-shot assignment, empty array parks the Group | manage | roster or selector for assignment | JSON array of up to 256 distinct names | — | `["worker-1","worker-2"]` | false |
| `FLASHLIGHT_PROJECTION_SELECTOR` | Pod label selector for continuous reconciliation | manage | roster or selector for assignment | Kubernetes label selector | — | `app=projector` | false |
| `FLASHLIGHT_SUBSCRIPTIONS` | External Groups to create once | manage | nonempty without assignment | JSON array of subscription policies | — | `[{"group":"billing","principal":"reader","retention":"replay","start":"earliest"}]` | false |
| `FLASHLIGHT_METRICS_LISTEN_ADDR` | Private background mTLS metrics listener | project, manage, rebuild | optional | numeric loopback IP and nonzero port | — | `127.0.0.1:9101` | false |
| `FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE` | Destination for Server Apply p95 samples | Server, hosting | optional | absolute file path | — | `/run/flashlight/apply.json` | false |
| `FLASHLIGHT_PROJECTION_CONCURRENCY` | Maximum simultaneous reconciliation attempts | project, rebuild | optional | decimal integer 1–4 | `4` | `2` | false |
| `FLASHLIGHT_PROJECTION_BATCH_KEYS` | Maximum distinct keys per reconciliation attempt | project, rebuild | optional | decimal integer 1–16 | `16` | `8` | false |
| `FLASHLIGHT_PROJECTION_WORK_MIB` | Encoded work budget in MiB, at least 4 plus batch keys | project, rebuild | optional | decimal integer up to 80 | `80` | `24` | false |
| `FLASHLIGHT_PROJECTION_MIN_INTERVAL` | Minimum spacing between reconciliation attempts | project, rebuild | optional | Go duration 0s–1s | `0s` | `5ms` | false |
| `FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE` | Trusted foreground Apply p95 sample source | project, rebuild | required with Apply budget | absolute file path | — | `/run/flashlight/apply.json` | false |
| `FLASHLIGHT_PROJECTION_APPLY_BUDGET` | Foreground Apply p95 threshold | project, rebuild | required with sample source | Go duration 1us–1m in whole microseconds | — | `20ms` | false |
| `FLASHLIGHT_REBUILD_RUN_ID` | Unique ID for the quiescent repair window | rebuild | required with checkpoint | messaging name | — | `orders-01` | false |
| `FLASHLIGHT_REBUILD_CHECKPOINT_FILE` | Private progress file for a resumable rebuild | rebuild | required with run ID or resume | absolute file path | — | `/repair/checkpoint` | false |
| `FLASHLIGHT_REBUILD_RESUME` | Resume a repair within the same quiescent window | rebuild | optional | true or false | `false` | `true` | false |

<!-- schema:end -->

## Hitch connection

`flashlight-init`, `flashlight`, `flashlight-project`, `flashlight-manage` and `flashlight-rebuild` use the same Hitch Go SDK over mTLS. [Choose the route and grant access](hitch.md) before launching each command. Direct mode must reach all advertised Store origins. Gateway mode must reach only the Gateway. Supplying both destinations or mixing data and operator credential settings in one process is an error. Unset unused settings, including empty variables.

Reserve one Hitch Keyspace per database. Grant the selected principal access. All authorized Document clients share access to all registered databases. Initialize each one before adding it to the Server's registry. Restart all replicas to change membership.

Use a data certificate with URI SAN `hitch://coordinator/<name>` for Direct or `hitch://client/<name>` for Gateway. Origins exclude credentials, paths, queries and fragments. Seed IDs are distinct positive decimal integers. Do not add whitespace between entries. Once a subscription opens it remains active while its context and connection are healthy.

Each index definition contains `collection`, `name` and `fields`. Each field contains a `path` array and a scalar `type`. Optional booleans `async` and `count` default to false. Count requires an asynchronous index. A change feed contains a `topic`, `partitions` (1–256) and `collections` (1–256 distinct names). Enroll every asynchronously indexed collection.

Use the initializer only on a new, empty Keyspace. The Server and workers read the immutable manifest. Neither initializer setting can change an existing Keyspace. See [index definitions](query.md#declare-indexes-at-initialization). The Hitch client loads its credentials at startup. They are separate from the reloadable inbound listener credentials.

## Projection worker

Provision the [Hitch messaging policy](changes.md#provision-the-feed) consistently on every Store before bootstrap. Topic, Group and consumer names use `[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}`. For static assignment run one `flashlight-project` per partition. For [managed assignment](managed.md) run one per worker identity and let Hitch record ownership. The worker uses the reserved Group `flashlight-projections`.

Set the static partition below the manifest partition count. For managed assignments use the worker principal ID in the Gateway client certificate and omit the partition. Use the Pod UID for Kubernetes discovery.

## Projection and rebuild limits

`flashlight-project` and `flashlight-rebuild` each share one [admission gate](governor.md) across all reconciliation attempts in the process. Each retry and each subdivision needs another permit. Scan reads, subscriptions, ACKs and control operations have separate costs.

Each worker stream admits up to four times the batch key limit within four ranges and 256 KiB. A rebuild scans at most eight records per page. Each attempt reserves at least 4 MiB plus 1 MiB per allowed batch key, including partial batches. Allow additional memory for decoded objects, scans and transport buffers.

A configured Server publishes a private p95 sample every five seconds for nonempty windows. Each window uses up to the latest 1,024 completed Apply handlers across local databases, including errors.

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

Choose a fresh run ID using the [consumer name syntax](#projection-worker). Keep it unchanged when resuming. Use an unused checkpoint path in a private persistent directory for a fresh run. Grant this process permission to inspect partition zero of the reserved Group to verify cluster identity. Set resume to `true` only for an existing matching checkpoint.

Use clean absolute paths for samples and checkpoints, with no trailing slash, `.` or `..` components. Keep them separate from credentials and from each other. Checkpoints contain primary keys. A rebuild leaves the Group cursor unchanged.

## Subscription manager

`flashlight-manage` uses the [Hitch connection settings](#hitch-connection) with the two operator settings in place of the data certificate and key. Gateway deployments must explicitly bind that operator. Supply the original `FLASHLIGHT_CHANGES` JSON. The manager checks the partition count against Hitch and trusts the operator to supply the correct Keyspace, Topic and enrolled collections. It has no Document credentials.

Issue a certificate with a `hitch://operator/<name>` URI SAN. Each external Group policy has `group`, `principal`, `retention` (`protected` or `replay`), `start` (`origin`, `earliest` or `latest`) and an optional enrolled `collection`. An explicit empty worker roster parks the projection Group.

Request external Group creation, assignment or both. For assignment set `FLASHLIGHT_PROJECTION_PRINCIPAL` and exactly one of the two roster settings. Without a selector the command exits after one pass. See [managed subscriptions](managed.md) for recovery, role separation and deployment examples.

## Background metrics

Set `FLASHLIGHT_METRICS_LISTEN_ADDR` to a numeric loopback address with a nonzero TCP port. Omit the setting to disable the listener.

The listener exposes only `GET /metrics` over HTTPS while the command runs. Supply `FLASHLIGHT_TLS_CERT_FILE`, `FLASHLIGHT_TLS_KEY_FILE` and `FLASHLIGHT_TLS_CLIENT_CA_FILE`. Grant the local scraper access via `FLASHLIGHT_TLS_METRICS_CLIENT_URIS`. Omitting this grant denies every scrape. This listener has no Document or probe routes.

Run the scraper in the same network namespace and choose distinct ports for processes sharing that namespace. Binding or serving failures stop the command. See [monitoring background work](operations.md#monitoring-background-work).

## Listener and TLS

The Server requires its certificate chain, matching private key, client CA bundle and a nonempty Document URI allowlist. Only clients on the metrics allowlist can scrape. A change binding requires an allowlisted Document URI and at most one Group per URI. The projection Group is reserved.

Every listener requires mTLS 1.3 or later. Match the single URI SAN of a verified client leaf exactly as described in the [authentication contract](authentication.md). Restrict network access and keep the three allowlists disjoint. Document and metrics identities can also use the health routes. Flashlight checks the inbound PEM files every five seconds and applies a valid replacement to new handshakes. Restart to change file paths or URI allowlists. See [mutual TLS and rotation](mutual-tls.md).

## HTTPS readiness probe

Run `flashlight-probe` from the host or at `/usr/local/bin/flashlight-probe` inside the image. All four settings are required. Within its two-second timeout, the probe must verify the server's certificate and endpoint identity, present the configured client certificate in response to that handshake's certificate request, and receive HTTP 204 from `/readyz`. The probe checks only its own connection.

The probe URL must have the exact path `/readyz` and exclude credentials, queries and fragments.

## HTTP limits and deadlines

Use positive Go duration strings such as `750ms` or `15s`, and positive decimal integers for counts. HTTP settings apply only to the Server. The unary RPCs share one pool. `WatchChanges` uses a separate pool so long-lived streams cannot occupy the slots needed by `AckChanges`. With the defaults a Server admits up to 32 watches and 32 unary calls concurrently. A full pool returns `RESOURCE_EXHAUSTED`. Other unary traffic can still delay an ACK.

Watch requests retain the normal request-body size and read limits. An idle stream has no overall Server deadline. The Server cancels the upstream subscription on disconnect, failed writes or drain. Allow proxies to flush streaming responses and pass idle heartbeats. See [the lease and retry rules](changes.md#consume-changes). The standalone projection worker and rebuild command use the configured Hitch route. See [request and storage limits](database-design.md).
