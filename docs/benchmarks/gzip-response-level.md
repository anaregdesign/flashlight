# Historical Document gzip response compression (Tarp)

This report compares negotiated Document RPC gzip levels with the embedded Tarp backend. It is not a Hitch performance baseline. Connect pools the writers and negotiates compression with Connect, gRPC, and gRPC-Web clients. [Flashlight #63](https://github.com/anaregdesign/flashlight/issues/63)

## Codec comparison

The initial codec check marshaled binary Protobuf responses with a fixed seed, then reused a gzip writer for 40 encodes per combination. The 25-row Query and 50-row List pages carried 4 KiB per document. The small Get carried 128 bytes. The fields used templated text, equal parts templated text and distinct URL-safe ASCII, or distinct URL-safe ASCII. Each row shows the compressed body size and mean encode time measured on Apple M3 Max with Go 1.27.4.

| Response | Payload | Default bytes | Level 3 bytes | BestSpeed bytes | Default µs | Level 3 µs | BestSpeed µs |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Get | Text | 188 | 189 | 191 | 5.4 | 5.1 | 4.8 |
| Get | Mixed | 237 | 239 | 242 | 7.4 | 7.2 | 6.5 |
| Get | Distinct | 247 | 247 | 265 | 7.4 | 7.2 | 5.5 |
| Query | Text | 1,012 | 1,014 | 1,032 | 138.9 | 66.3 | 41.7 |
| Query | Mixed | 39,639 | 39,635 | 40,201 | 266.5 | 220.3 | 193.0 |
| Query | Distinct | 79,907 | 79,907 | 89,458 | 414.1 | 364.5 | 216.5 |
| List | Text | 1,763 | 1,769 | 1,805 | 271.8 | 137.3 | 77.9 |
| List | Mixed | 79,025 | 79,014 | 80,364 | 560.9 | 453.4 | 480.3 |
| List | Distinct | 159,761 | 159,761 | 178,874 | 827.3 | 755.2 | 435.8 |

Level 3 kept the sampled page sizes within 0.35% of the default. BestSpeed produced roughly 12% more bytes for the distinct pages. At a shared 100 Mbit/s, those extra bytes take about 0.76 ms per Query page and 1.53 ms per List page to transfer once the link serves that page.

## RPC comparison

The comparison used the Docker workload runner on Apple M3 Max, Linux/arm64 Docker Desktop, four Server CPUs, and two client CPUs. The two Server images used commit `82c520342022794c8fe32c0f529ee2d8ccefbffa`, with the Document gzip level as the only production difference. Both used Go 1.26.11 and Tarp v0.17.0. The Go 1.27.4 client ran over mutual TLS. Prometheus scraped at one-second intervals. Each run used a fresh 10,000-document fixture, 3 seconds of warmup, and 12 seconds of closed-loop load.

Query and List used 16 workers and distinct 4 KiB payloads, with 25 rows per Query page and 50 rows per List page. Read-only Query used `-query-write-percent=0`. The small Get profile used the `point-mixed` scenario with eight workers and 128-byte payloads. The 100 Mbit/s runs applied a Linux HTB class to Server egress to the workload client's IPv4 address after warmup. This class left Prometheus traffic on the regular bridge path.

Client latency and body bytes are per RPC in the named profile. Query p95 uses the first page, while its throughput includes both pages. CPU time is process CPU divided by successful Document RPCs across each run. HTTP time is the mean Prometheus duration for the named method.

| Profile | Gzip level | Successful RPC/s | Client p95 (ms) | Body bytes/RPC | Mean HTTP (ms) | Server CPU/RPC (ms) | Client CPU/RPC (ms) |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Read-only Query, local | Default | 1,877 | 14.68 | 78,902 | 3.39 | 1.74 | 0.88 |
| Read-only Query, local | 3 | 1,894 | 14.68 | 79,222 | 3.24 | 1.71 | 0.89 |
| Read-only Query, 100 Mbit/s | Default | 133 | 133.59 | 78,885 | 2.18 | 2.46 | 1.34 |
| Read-only Query, 100 Mbit/s | 3 | 133 | 130.02 | 79,212 | 2.26 | 2.49 | 1.29 |
| List, local | Default | 984 | 27.26 | 156,621 | 6.66 | 3.41 | 1.65 |
| List, local | 3 | 981 | 27.26 | 157,313 | 6.55 | 3.38 | 1.67 |
| List, 100 Mbit/s | Default | 66 | 257.56 | 156,622 | 4.19 | 4.49 | 2.31 |
| List, 100 Mbit/s | 3 | 66 | 257.81 | 157,313 | 4.00 | 4.15 | 2.16 |
| Get, local | Default | 4,820 | 0.39 | 422 | 0.09 | 0.20 | 0.10 |
| Get, local | 3 | 4,960 | 0.39 | 423 | 0.09 | 0.19 | 0.10 |

The read-only Query pair showed a 4.4% reduction in mean local HTTP time, with nearly unchanged throughput and p95. List and Get latency were similar across levels. High-entropy page bodies increased by roughly 0.4%. At 100 Mbit/s the pairs delivered the same rounded throughput with no traffic-class drops. Each row represents one run.

Four companion runs used the default Query mix of reads and indexed updates. In the local pair, mean Apply mutation wait varied from 62 to 291 ms while mean Tarp commit time varied from 6.34 to 21.34 ms. Those writes occupied closed-loop workers and drove Query throughput from 963 to 393 pages/s. The read-only controls isolate the transport from this write contention. Prometheus request counts reconciled with the workload across all 14 runs.

## Reproduce the read-only pair

Build two Server images from `82c520342022794c8fe32c0f529ee2d8ccefbffa` and vary only the Document compressor level. Run the [original workload runner](https://github.com/anaregdesign/flashlight/blob/82c520342022794c8fe32c0f529ee2d8ccefbffa/benchmarks/workloads.sh) sequentially for each image with a new output directory. The [current runner](../../benchmarks/README.md) requires Hitch.

```sh
BENCH_SERVER_IMAGE="$image" BENCH_OUTPUT_DIR="$output" \
  benchmarks/workloads.sh indexed-query -workers 16 -documents 10000 \
    -payload-bytes 4096 -page-size 25 -query-write-percent=0 -warmup 3s -duration 12s
```

For constrained-link comparisons, put a Server-side HTB class on the benchmark client's IPv4 destination and start the measurement after applying the cap. Compare throughput with bytes per RPC and check the class drop counters alongside Prometheus scrape health. This control also applies to experiments with the compression size threshold.
