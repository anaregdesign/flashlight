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
| `indexed-export` | Read-only exports of bounded tenant time ranges through a ready compound index. Each worker follows continuation tokens until the range is complete. |
| `batch-enrichment` | BatchGet lookups for a feed of document references that can include missing and repeated IDs. |
| `hot-transaction` | Optimistic two-document inventory transfers, concentrated on a configurable set of hot IDs. |
| `batch-ingest` | Create-only event batches against an initially empty collection. |
| `rolling-retention` | Each successful Apply creates one new event and deletes one expired event atomically. Workers own separate sequences, keeping the live document count steady. |
| `collection-scan` | Repeated full collection walks, with an independent pagination cursor per worker. |

Run `go run ./sdk/cmd/flashlight-bench -help` for workload options. The runner accepts those flags after the scenario, except the connection and setup controls it manages. Workers start their next operation after the previous one completes. Clients finish outstanding operations when the scheduled duration ends.

Use `-query-write-percent=0` for read-only Query measurements. The default allocates 20% of indexed Query actions to updates.

For `indexed-export`, use `-export-range-documents` to set the requested rows per tenant range. It defaults to 200 and is capped by the selected tenant's document count. `-page-size` controls the rows requested per page. The default field mask includes nested fields. Use `-export-projected=false` to return full documents.

For `batch-enrichment`, use `-batch-size` to set the number of references per BatchGet. `-batch-missing-percent` defaults to 20 and applies to newly generated references. `-batch-duplicate-percent` defaults to 10 and controls the chance that each reference after the first repeats an earlier reference in the same batch. Setting it to zero generates unique references within each batch. Use `-batch-projected` to select only enrichment fields.

For `hot-transaction`, use `-transaction-concurrency` to bound SDK concurrency for transactions drawn from the hot set while keeping `-workers` fixed. The transaction latency includes time spent waiting for a limiter slot. Transactions drawn from the full key range continue through the ordinary SDK path.

For `rolling-retention`, keep `-documents` at least as large as `-workers`. The client counts the new event in `documents_written` for each successful replacement. Each of those replacements also deletes one event. Use a longer run or a smaller DATA segment target when measuring compaction, and check the selected DATA and unlink metrics for evidence that reclamation occurred.

The workload accepts gzip responses by default. Compare an otherwise identical run with `-response-gzip=false` when investigating the cost of response compression.

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `BENCH_OUTPUT_DIR` | Temporary directory | Directory for the result files. |
| `BENCH_SERVER_IMAGE` | Build from checkout | Reuse a local Flashlight image for a controlled comparison. |
| `BENCH_CLIENT_BINARY` | Build from checkout | Reuse a Linux SDK benchmark executable built for the Docker engine's architecture. |
| `BENCH_SERVER_CPUS` | `4` | Server container CPU quota. |
| `BENCH_CLIENT_CPUS` | `2` | Workload container CPU quota. |
| `BENCH_MAX_IN_FLIGHT` | `32` | Flashlight HTTP admission limit. |
| `BENCH_TARP_VALUE_CACHE_BYTES` | `134217728` | Tarp value-cache budget. |
| `BENCH_TARP_TARGET_SEGMENT_BYTES` | `268435456` | Tarp DATA segment rotation target. |
| `BENCH_PROMETHEUS_IMAGE` | Pinned `prom/prometheus:v3.5.0` | Prometheus image. |

## Paired runs

Use `python3 benchmarks/workload_matrix.py --list` to see the named profiles and their exact workload flags. The matrix runs profiles sequentially, reuses one SDK binary, and initializes a fresh database for every run. It pins local Server images by ID and records the run order in `matrix.json`.

Build a local image for each revision you are comparing. The following example measures BatchGet with repeated and unique references on both images twice. Choose a new output directory for each matrix.

```sh
baseline=$(docker image inspect --format '{{.Id}}' flashlight:baseline)
candidate=$(docker image inspect --format '{{.Id}}' flashlight:candidate)
output=/tmp/flashlight-batch-pairs

python3 benchmarks/workload_matrix.py "$output" \
  --baseline "$baseline" --candidate "$candidate" \
  --profile batch-enrichment-duplicates --profile batch-enrichment-unique \
  --repeat 2 --duration 24s --warmup 4s
python3 benchmarks/summarize_workloads.py --phases "$output" > "$output/summary.md"
```

Omit `--candidate` to measure one image. Without `--profile`, the matrix runs all named profiles. The defaults are one repetition, 16 seconds of measured load, and four seconds of warmup. With two images, the matrix alternates their order across profiles and repetitions. Use `--client` to supply a prebuilt SDK benchmark executable. CPU, admission, storage, and Prometheus environment overrides apply to every run in the matrix.

Compare the same profile across images to assess a code change. Compare matched profiles on one image to isolate the workload setting. The matched controls cover duplicate versus unique enrichment keys, one versus 25 rows per collection-scan page, projected versus full indexed export, and one versus eight retention workers.

## Output

- `workload.json` has the measurement timestamps, client latency, throughput, and errors. `response_body_bytes` records the HTTP payload consumed by the client by RPC after transport framing and before Connect decompression. `client_process_cpu_seconds` records user and system CPU time on Linux and macOS. Fixture creation and warmup complete before the measured workload starts.
- `prometheus-before.json` and `prometheus-after.json` contain the actual samples from the last quiet scrape before starting the workload and a fresh scrape after all requests drain.
- `prometheus.json` contains scrape health, counter changes, histogram and summary deltas, classic histogram quantiles, and a timeline of selected resource metrics. Histogram sums, means, and percentiles use the metric's native unit. The file includes the PromQL expressions used to derive the percentiles and fetch the timeline. Percentiles use Prometheus histogram interpolation. The workload report has client-side latency percentiles.
- `environment.txt` records the checkout state, toolchain, runtime, image IDs, SDK executable SHA-256, workload arguments, and settings. Log files capture the setup and container outputs.

The Markdown analyzer accepts individual run directories or a matrix directory. It shows client goodput and errors, SDK versus Server RPC counts, transaction amplification, Apply queue and commit statistics, read work, and process resources. `--phases` includes observation counts and duration sums for the Flashlight and Tarp phases. Paired comparisons check image IDs against the plan and require identical SDK executable hashes, workload flags, and runtime settings.

The runner reports a failed run if Prometheus misses a scrape in the measurement interval or detects a counter reset. Use the preserved files to diagnose the failure. Client percentiles include failed attempts, so compare them with successful throughput and error counts. One SDK transaction can issue multiple RPCs, and client delivery and Server completion can diverge around timeouts. Peak RSS is the highest value sampled at the one-second scrape cadence. Treat each pair as a measurement of its host, CPU quotas, storage, and dataset. Repeat pairs to assess run-to-run variation.

See the measured profiles and follow-up Issues in the [expanded workload comparison](../docs/benchmarks/workload-expansion-2026-12-01.md) and the [initial workload results](../docs/benchmarks/workloads-2026-12-01.md).
