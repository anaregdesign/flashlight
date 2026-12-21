# Flashlight workload benchmarks

Run `benchmarks/workloads.sh` with a local Docker engine, Bash, Git, a [supported Go toolchain](../README.md#development), Python 3.9 or later, curl, and OpenSSL 1.1.1 or later. It builds Flashlight from the checkout and the SDK workload for the Docker engine's architecture. Direct mode puts both on a private bridge with three pinned Hitch Stores and Prometheus. Set `HITCH_FIXTURE_MODE=gateway` to isolate the Stores on a separate internal bridge. Only the Gateway joins both bridges. The initializer installs the scenario's index catalog in a new Keyspace. Stores use fresh volumes; Flashlight has no data volume. Published endpoints bind to host loopback and use mTLS. Resources and temporary credentials are removed when the runner exits.

```sh
BENCH_OUTPUT_DIR=/tmp/flashlight-point-16 \
  benchmarks/workloads.sh point-mixed -workers 16 -documents 20000 \
    -payload-bytes 1024 -warmup 5s -duration 30s
```

Use a new output directory outside the checkout for each run. Omit `BENCH_OUTPUT_DIR` to allocate and print a temporary directory. Run comparisons sequentially on the same otherwise idle host, with the same Docker resources, and vary one setting at a time.

| Scenario | Workload |
| --- | --- |
| `point-mixed` | Activity traffic with 80% Get, 15% Patch, and 5% BatchGet. Reads and writes favor popular documents. |
| `indexed-query` | Order feeds paginated by tenant and update time, with concurrent updates to indexed fields. |
| `indexed-query-projected` | The same feed and updates, with a field mask on Query. |
| `indexed-export` | Read-only exports of bounded tenant time ranges through a declared compound index. Each worker follows continuation tokens until the range is complete. |
| `batch-enrichment` | BatchGet lookups for a feed of document references that can include missing and repeated IDs. |
| `hot-transaction` | Optimistic two-document inventory transfers, concentrated on a configurable set of hot IDs. |
| `batch-ingest` | Create-only event batches against an initially empty collection. |
| `rolling-retention` | Each successful Apply creates one new event and deletes one expired event atomically. Workers own separate sequences, keeping the live document count steady. |
| `collection-scan` | Repeated full collection walks, with an independent pagination cursor per worker. |

Run `go run ./sdks/go/cmd/flashlight-bench -help` for workload options. The runner accepts those flags after the scenario, except the connection and setup controls it manages. When invoking the workload binary yourself, set `-url https://<host>:8080`, `-ca`, `-cert` and `-key`. The listener requires TLS 1.3 and a client certificate whose only URI SAN has the Document role. Use a separate metrics certificate for Prometheus. Workers start their next operation after the previous one completes. Clients finish outstanding operations when the scheduled duration ends.

Use `-query-write-percent=0` for read-only Query measurements. The default allocates 20% of indexed Query actions to updates.

For `indexed-export`, use `-export-range-documents` to set the requested rows per tenant range. It defaults to 200 and is capped by the selected tenant's document count. `-page-size` controls the rows requested per page. The default field mask includes nested fields. Use `-export-projected=false` to return full documents.

For `batch-enrichment`, use `-batch-size` to set the number of references per BatchGet. `-batch-missing-percent` defaults to 20 and applies to newly generated references. `-batch-duplicate-percent` defaults to 10 and controls the chance that each reference after the first repeats an earlier reference in the same batch. Setting it to zero generates unique references within each batch. Use `-batch-projected` to select only enrichment fields.

For `hot-transaction`, use `-transaction-concurrency` to bound SDK concurrency for transactions drawn from the hot set while keeping `-workers` fixed. The transaction latency includes time spent waiting for a limiter slot. Transactions drawn from the full key range continue through the ordinary SDK path.

For `rolling-retention`, keep `-documents` at least as large as `-workers`. The client counts the new event in `documents_written` for each successful replacement. Each replacement also deletes one event. This measures foreground work under TTL-like churn, not proof of Hitch space reclamation.

The workload accepts gzip responses by default. Compare an otherwise identical run with `-response-gzip=false` when investigating the cost of response compression.

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `BENCH_OUTPUT_DIR` | Temporary directory | Directory for the result files. |
| `BENCH_SERVER_IMAGE` | Build from checkout | Reuse a local Flashlight image for a controlled comparison. |
| `BENCH_CLIENT_BINARY` | Build from checkout | Reuse a Linux SDK benchmark executable built for the Docker engine's architecture. |
| `BENCH_SERVER_CPUS` | `4` | Server container CPU quota. |
| `BENCH_CLIENT_CPUS` | `2` | Workload container CPU quota. |
| `BENCH_MAX_IN_FLIGHT` | `32` | Flashlight HTTP admission limit. |
| `HITCH_FIXTURE_MODE` | `direct` | Choose `direct` or `gateway` for Flashlight and the initializer. |
| `HITCH_FIXTURE_GATEWAY_CPUS` | `2` | CPU quota for the Gateway container, when running. |
| `HITCH_FIXTURE_STORE_CPUS` | `2` | CPU quota for each of the three Store containers. |
| `BENCH_PROMETHEUS_IMAGE` | Digest-pinned `prom/prometheus:v3.5.0` | Prometheus image. |

[`scripts/hitch-fixture.sh`](../scripts/hitch-fixture.sh) pins the Hitch Store and Gateway `v0.19.0` image digests and fixture topology. See also the [multi-key projection workload](projection.md). Set `HITCH_FIXTURE_SUBNET` and, in Gateway mode, `HITCH_FIXTURE_STORE_SUBNET` to distinct unused private subnets if Docker cannot assign them automatically. The benchmark catalog and 10-second operation timeout are fixed by the runner. The fixture topology is a controlled comparison, not a production capacity model.

## Paired runs

Use `python3 benchmarks/workload_matrix.py --list` to see profiles and their exact workload flags. The matrix runs profiles sequentially and initializes a fresh namespace for every run. SDK builds use the same runner checkout and Go build cache; pair validation checks that the resulting executable hashes agree. It pins Server images by ID and records the run order in `matrix.json`.

Build images from clean Hitch-backed checkouts and label each with the full source SHA. The Dockerfile supplies `io.github.anaregdesign.flashlight.backend=hitch-sdk`; the label alone does not make an older image comparable. Use the same connection mode for every run in a matrix. Pairing checks the mode, Gateway image digest, image ID and CPU quota. Run the matrix from a clean checkout, using explicit paths to the intended baseline and candidate checkouts. This example compares both images on repeated and unique BatchGet references.

```sh
baseline_checkout=/path/to/baseline-checkout
candidate_checkout=/path/to/candidate-checkout
for variant in baseline candidate; do
  case "$variant" in
    baseline) source_dir=$baseline_checkout ;;
    candidate) source_dir=$candidate_checkout ;;
  esac
  test -z "$(git -C "$source_dir" status --porcelain)" || exit 1
  revision=$(git -C "$source_dir" rev-parse HEAD)
  docker build --label "org.opencontainers.image.revision=$revision" \
    --tag "flashlight:$variant" "$source_dir" || exit 1
done

output=/tmp/flashlight-batch-pairs
python3 benchmarks/workload_matrix.py "$output" \
  --baseline flashlight:baseline --candidate flashlight:candidate \
  --profile batch-enrichment-duplicates --profile batch-enrichment-unique \
  --repeat 3 --duration 24s --warmup 4s
python3 benchmarks/summarize_workloads.py "$output" > "$output/summary.md"
```

Omit `--candidate` to measure one image. Without `--profile`, the matrix runs all named profiles. The defaults are one repetition, 16 seconds of measured load, and four seconds of warmup. With two images, the matrix alternates their order across profiles and repetitions. Use `--client` to supply a prebuilt SDK executable with clean Go VCS metadata. Runner-managed builds record their Git state directly, including in linked worktrees where Go does not embed VCS stamps. CPU, admission, storage, and Prometheus environment overrides apply to every run in the matrix.

Compare the same profile across images to assess a code change. Compare matched profiles on one image to isolate the workload setting. The matched controls cover duplicate versus unique enrichment keys, one versus 25 rows per collection-scan page, projected versus full indexed export, and one versus eight retention workers.

## Captures and retention

- `workload.json` has the measurement timestamps, client latency, throughput, and errors. `response_body_bytes` records the HTTP payload consumed by the client by RPC after transport framing and before Connect decompression. `client_process_cpu_seconds` records user and system CPU time on Linux and macOS. Fixture creation and warmup complete before the measured workload starts.
- `prometheus-before.json` and `prometheus-after.json` contain the actual samples from the last quiet scrape before starting the workload and a fresh scrape after all requests drain.
- `prometheus.json` contains scrape health, counter changes, histogram and summary deltas, classic histogram quantiles, and a timeline of selected resource metrics. Histogram sums, means, and percentiles use the metric's native unit. The file includes the PromQL expressions used to derive the percentiles and fetch the timeline. Percentiles use Prometheus histogram interpolation. The workload report has client-side latency percentiles.
- `environment.txt` (capture schema 2) and `client-build.txt` record runner, Server, and SDK revisions and build state, binary hash, host and Docker resources, Store and Server image identities, topology, CPU quotas, catalog, and workload arguments. Log files capture setup and container outputs.

The Markdown analyzer reports [admission](../docs/prometheus.md) for each pool with capacity, peak sampled occupancy and rejection counts by reason. A short burst can fall between scrapes. The resource table sums overloads across pools. Boundary scrapes require zero occupied slots and zero active HTTP and RPC handlers.

The Markdown analyzer shows client goodput and errors, SDK-to-Server RPC counts, transaction amplification, Hitch Apply attempts and outcomes, covering row work, and process resources. Paired comparisons require a clean runner and SDK build, match Server revisions and IDs against the plan, and require matching workload arguments, SDK hashes, topology, image identities for dependencies, and runtime settings. A dirty standalone capture can help diagnose a problem but is not a baseline.

The runner rejects missed scrapes, decreases between successive observations of the same captured `_total` counter series, and changes in `process_start_time_seconds` for the same Flashlight target. Validation spans both boundary scrapes and the samples in between. A decrease invalidates the run even if a later sample recovers past the starting value. The first observation of a new series establishes its baseline; it is not itself a reset. Events that leave no evidence in the sampled metrics may go undetected. The runner retains the samples and detected discontinuities in `prometheus.json` for diagnosis but does not mark the capture complete, so it cannot be used in a comparison.

Client percentiles include failed attempts: compare latency with successful throughput, error counts, and Hitch outcomes. One SDK transaction can issue multiple RPCs, and client delivery and Server completion can diverge around timeouts. Peak RSS is sampled at one-second intervals. The readiness gauge reflects the latest on-demand manifest check. The benchmark checks readiness before the workload and does not schedule additional health traffic during measurement. Report individual paired deltas and their variation, then summarize only representative measured results.

The manual [Benchmarks workflow](../.github/workflows/benchmarks.yml) takes a full baseline SHA and a profile; its selected ref is the candidate. It alternates three pairs and uploads the matrix, measurements, and diagnostics for **30 days**. Keep significant raw captures and their `matrix.json` together in an approved artifact store if they must outlive workflow retention. Publish a concise measured report or Issue with both SHAs, profile, topology, run count, variation, and a link to the raw artifacts. Do not commit transient outputs or executables.

The [historical reports](../docs/benchmarks/) retain Tarp-era measurements and their original runner references. They are not Hitch baselines.
