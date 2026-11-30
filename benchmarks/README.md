# Flashlight workload benchmarks

Run `benchmarks/workloads.sh` with a local Docker engine, Bash, Git, a [supported Go toolchain](../README.md#development), Python 3.9 or later, curl, and OpenSSL 1.1.1 or later. It builds Flashlight from the current checkout, builds the Go SDK workload for the Docker host, and runs both with Prometheus. The containers use a private bridge, mutual TLS, and fresh Docker volumes for database and Admin state. Published readiness and query endpoints bind to host loopback. The runner removes its containers, volumes, network, and temporary credentials when it exits.

```sh
BENCH_OUTPUT_DIR=/tmp/flashlight-point-16 \
  benchmarks/workloads.sh point-mixed -workers 16 -documents 20000 \
    -payload-bytes 1024 -warmup 5s -duration 30s
```

Use a new output directory for each run. Omit `BENCH_OUTPUT_DIR` to have the runner allocate a directory and print its path. Run comparisons sequentially on the same host and vary one setting at a time.

| Scenario | Workload |
| --- | --- |
| `point-mixed` | Activity traffic with 80% Get, 15% Patch, and 5% BatchGet. Reads and writes favor popular documents. |
| `indexed-query` | Order feeds paginated by tenant and update time, with concurrent updates to indexed fields. |
| `indexed-query-projected` | The same feed and updates, with a field mask on Query. |
| `hot-transaction` | Optimistic two-document inventory transfers, concentrated on a configurable set of hot IDs. |
| `batch-ingest` | Create-only event batches against an initially empty collection. |
| `collection-scan` | Repeated full collection walks, with an independent pagination cursor per worker. |

Run `go run ./sdk/cmd/flashlight-bench -help` for workload options. The runner accepts those flags after the scenario, except the connection and setup controls it manages. Workers start their next operation after the previous one completes. Clients finish outstanding operations when the scheduled duration ends.

Use `-query-write-percent=0` for read-only Query measurements. The default allocates 20% of indexed Query actions to updates.

For `hot-transaction`, use `-transaction-concurrency` to bound SDK concurrency for transactions drawn from the hot set while keeping `-workers` fixed. The transaction latency includes time spent waiting for a limiter slot. Transactions drawn from the full key range continue through the ordinary SDK path.

The workload accepts gzip responses by default. Compare an otherwise identical run with `-response-gzip=false` when investigating the cost of response compression.

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `BENCH_OUTPUT_DIR` | Temporary directory | Directory for the result files. |
| `BENCH_SERVER_IMAGE` | Build from checkout | Reuse a local Flashlight image for a controlled comparison. |
| `BENCH_SERVER_CPUS` | `4` | Server container CPU quota. |
| `BENCH_CLIENT_CPUS` | `2` | Workload container CPU quota. |
| `BENCH_MAX_IN_FLIGHT` | `32` | Flashlight HTTP admission limit. |
| `BENCH_TARP_VALUE_CACHE_BYTES` | `134217728` | Tarp value-cache budget. |
| `BENCH_TARP_TARGET_SEGMENT_BYTES` | `268435456` | Tarp DATA segment rotation target. |
| `BENCH_PROMETHEUS_IMAGE` | Pinned `prom/prometheus:v3.5.0` | Prometheus image. |

## Output

- `workload.json` has the measurement timestamps, client latency, throughput, and errors. `response_body_bytes` records the HTTP payload consumed by the client by RPC after transport framing and before Connect decompression. `client_process_cpu_seconds` records user and system CPU time on Linux and macOS. Fixture creation and warmup complete before the measured workload starts.
- `prometheus-before.json` and `prometheus-after.json` contain the actual samples from the last quiet scrape before starting the workload and a fresh scrape after all requests drain.
- `prometheus.json` contains scrape health, counter changes, histogram and summary deltas, classic histogram quantiles, and a timeline of selected resource metrics. Histogram sums, means, and percentiles use the metric's native unit. The file includes the PromQL expressions used to derive the percentiles and fetch the timeline. Percentiles use Prometheus histogram interpolation. The workload report has client-side latency percentiles.
- `environment.txt` records the checkout state, toolchain, runtime, images, workload arguments, and settings. Log files capture the setup and container outputs.

The runner reports a failed run if Prometheus misses a scrape in the measurement interval or detects a counter reset. Use the preserved files to diagnose the failure. A local Docker run characterizes the measured CPU quotas, device, and dataset. Record those conditions when comparing results or filing an Issue.

See the [December 2026 benchmark results](../docs/benchmarks/workloads-2026-12-01.md) for measured profiles and follow-up Issues.
