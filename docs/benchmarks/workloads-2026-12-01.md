# Historical workload measurements, 2026-12-01 (Tarp)

These measurements used an instrumented Tarp build, not a Hitch baseline. [Benchmark implementation and findings tracker](https://github.com/anaregdesign/flashlight/issues/60) · [Current Hitch runner](../../benchmarks/README.md)

## Environment and method

- Apple M3 Max with Docker Desktop 4.100.1, Linux/arm64 Docker Engine 29.9.3, 16 VM CPUs and approximately 16 GiB of VM memory. The Server had a quota of four CPUs and the SDK client had a quota of two. The Server used a fresh Docker named volume for each run and allowed 32 simultaneous Document requests.
- The working tree on base commit `b2589145c0355f36cf0b88ee057bbe3e96a94c10` supplied the instrumented Server and SDK benchmark. The Server image was built with Go 1.26.11 and included Tarp v0.17.0. The workload was built with Go 1.27.4. Prometheus v3.5.0 scraped through mTLS at one-second intervals.
- Each profile used seed 1, 4 seconds of warmup, and 24 seconds of closed-loop operation launches. In-flight operations completed before the final scrape. The reported rates divide successful operations or documents by client elapsed time, including drain. Client percentiles cover all attempts and use bounded histogram estimates.
- Server timings are histogram sum deltas divided by count deltas. Quiet boundary scrapes bracketed the workload, with 26 successful scrapes per run and zero scrape failures across 11 runs. The Prometheus RPC counts matched SDK operations, with transaction retries reconciled through the callback counts. Query and List row counts also matched the SDK output.

These runs characterize the local Docker environment and the selected datasets. The first point-mixed preflight at eight workers measured 681 patches/s versus 900 in the final run. Queue wait accounted for more than 84% of Apply handler time in both observations. Use the measured distributions and repeated controls to assess changes.

## Results

| Profile | Successful throughput | Client p95 | Evidence |
| --- | ---: | ---: | --- |
| Mixed traffic, 8 workers | 900 patches/s | 10.49 ms Patch | 5.75 ms mean mutation wait out of 6.82 ms in Apply. |
| Mixed traffic, 32 workers | 682 patches/s | 75.50 ms Patch | 43.45 ms mean mutation wait out of 44.87 ms in Apply. |
| Indexed Query, full documents and gzip | 1,736 pages/s | 13.63 ms first page | 3.52 ms mean HTTP time compared with 0.41 ms in the Query handler. |
| Indexed Query, field mask and gzip | 5,619 pages/s | 2.36 ms first page | 0.56 ms mean HTTP time and 0.34 ms in the Query handler. |
| Indexed Query, full documents without gzip | 4,992 pages/s | 3.54 ms first page | 1.00 ms mean HTTP time and 0.35 ms in the Query handler. |
| Indexed Query, full documents and gzip repeat | 1,761 pages/s | 13.63 ms first page | 3.51 ms mean HTTP time and 0.42 ms in the Query handler. |
| Hot transactions, 4 hot keys | 652 transactions/s | 54.53 ms transaction | 4,566 SDK aborts in 20,235 logical attempts and 2.77 Apply RPCs per logical attempt. |
| Hot transactions, 256 hot keys | 904 transactions/s | 35.65 ms transaction | 2 SDK aborts in 21,708 logical attempts and 1.15 Apply RPCs per logical attempt. |
| Insert, 1 document per Apply | 734 documents/s | 20.97 ms Apply | 17,630 durable commits at 1.30 ms mean Tarp commit duration. |
| Insert, 32 documents per Apply | 16,996 documents/s | 19.92 ms Apply | 12,754 durable commits at 1.68 ms mean Tarp commit duration. Three DATA segments were selected by the end. |
| Collection scan, 50 documents per page | 996 pages/s | 27.26 ms List | 6.63 ms mean HTTP time compared with 0.68 ms in the List handler and 0.60 ms in the scan phase. |

The two point-mixed runs had the same request mix, including single-document patches. Increasing the worker count increased mutation wait from 84.3% to 96.8% of Apply handler time. Batching the insert workload improved documents/s by 23.1×. `flashlight_storage_commit_duration_seconds` covers the whole Tarp Apply call, which includes engine preparation and durable publication.

The Query response shapes returned 25 documents per page, read 25 documents per page, and examined 26 index entries per page. The indexed updates submitted 3.69–3.75 records per successful patch, including document, secondary-index, and update-time records. The List workload decoded 1.02 candidates per returned row. The mean HTTP-to-handler time difference was 3.11 ms for the original full Query profile and 5.94 ms for List. Changing gzip negotiation for full Query responses reduced that difference to 0.66 ms while holding the returned shape and per-page index work constant. The control used local transport and these payloads. Compressed bytes and latency on constrained network links were outside these runs.

## Historical workload arguments

The commands below record the inputs for the instrumented working tree, not a clean revision by themselves. The [subsequently committed runner](https://github.com/anaregdesign/flashlight/blob/82c520342022794c8fe32c0f529ee2d8ccefbffa/benchmarks/workloads.sh) is a reference for that methodology; a run with it is a new measurement.

Run the cases sequentially with the same Server image and default runner limits. Each command below uses `-duration 24s -warmup 4s`.

```sh
benchmarks/workloads.sh point-mixed -workers 8 -documents 12000 -payload-bytes 1024 -batch-size 16 -duration 24s -warmup 4s
benchmarks/workloads.sh point-mixed -workers 32 -documents 12000 -payload-bytes 1024 -batch-size 16 -duration 24s -warmup 4s
benchmarks/workloads.sh indexed-query -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25 -duration 24s -warmup 4s
benchmarks/workloads.sh indexed-query-projected -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25 -duration 24s -warmup 4s
benchmarks/workloads.sh hot-transaction -workers 16 -documents 1024 -hot-keys 4 -payload-bytes 128 -duration 24s -warmup 4s
benchmarks/workloads.sh hot-transaction -workers 16 -documents 1024 -hot-keys 256 -payload-bytes 128 -duration 24s -warmup 4s
benchmarks/workloads.sh batch-ingest -workers 8 -payload-bytes 1024 -batch-size 1 -duration 24s -warmup 4s
benchmarks/workloads.sh batch-ingest -workers 8 -payload-bytes 1024 -batch-size 32 -duration 24s -warmup 4s
benchmarks/workloads.sh collection-scan -workers 16 -documents 20000 -payload-bytes 4096 -page-size 50 -duration 24s -warmup 4s
benchmarks/workloads.sh indexed-query -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25 -duration 24s -warmup 4s -response-gzip=false
benchmarks/workloads.sh indexed-query -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25 -duration 24s -warmup 4s -response-gzip=true
```

## Follow-up issues

- Reduce queueing on the serialized Apply path and compare against explicit client batching. [Flashlight #61](https://github.com/anaregdesign/flashlight/issues/61)
- Evaluate SDK retry policy under high contention while preserving revision checks and commit outcomes. [Flashlight #62](https://github.com/anaregdesign/flashlight/issues/62)
- Reduce response compression overhead and measure the throughput and bandwidth tradeoff. [Flashlight #63](https://github.com/anaregdesign/flashlight/issues/63)
- Expose engine-level foreground write phase telemetry for Tarp Apply. [Tarp #214](https://github.com/anaregdesign/tarp/issues/214)
