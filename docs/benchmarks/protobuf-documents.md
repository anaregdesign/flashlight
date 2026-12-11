# Historical typed Document benchmark (Tarp)

The 2026-11-30 run measured the Flashlight typed Document view at commit `f0b8a02` with Tarp v0.17.0. [Measured source](https://github.com/anaregdesign/flashlight/tree/f0b8a029bf2eb5ca2e7ba21ff7eb23f2a74721d8)

This is a historical Tarp measurement, not a Hitch baseline. Use the [original runner](https://github.com/anaregdesign/flashlight/blob/f0b8a029bf2eb5ca2e7ba21ff7eb23f2a74721d8/benchmarks/document_formats.sh) from the measured commit to reproduce its code, schema, and storage format. Use the [current runner](../../benchmarks/README.md) for Hitch.

- Go 1.27.4 in a Linux/arm64 Docker container on an Apple M3 Max, with four available CPUs and `GOMAXPROCS=4`.
- 64 documents per dataset. Small and large documents contain 8 and 96 nested line objects, respectively. The compound index uses a nested country string and a signed 64-bit integer.
- RPC measurements use binary Connect over loopback with compression disabled. They include client and server work. The datasets and requests are built before timing. The index rebuild calls the store directly and publishes a new generation over 64 documents.
- Apply replaces 16 documents durably. Indexed Apply changes the indexed values. The update-time check reads 16 existing documents in one request without committing a write.
- The table records the median of three samples with a 500 ms benchmark target. Allocation counts and allocated bytes are cumulative per operation. Latencies are sample means.

```sh
BENCH_IMAGE=golang:1.27.4-bookworm BENCH_COUNT=3 BENCH_TIME=500ms BENCH_CPU=4 \
  ./benchmarks/document_formats.sh
```

## Operations

| Dataset | Operation | Documents/op | ms/op | Allocated bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Small | Get with all fields | 1 | 0.165 | 57,816 | 1,477 |
| Small | Get with metadata only | 1 | 0.101 | 35,207 | 788 |
| Small | BatchGet with all fields | 8 | 0.910 | 404,979 | 11,380 |
| Small | Query with all fields | 8 | 0.927 | 406,280 | 11,394 |
| Small | Check update time | 16 | 0.758 | 411,764 | 10,575 |
| Small | Apply without index | 16 | 3.630 | 1,376,493 | 25,709 |
| Small | Apply with index update | 16 | 3.875 | 2,002,203 | 28,191 |
| Small | Index rebuild | 64 | 8.686 | 4,361,067 | 59,595 |
| Large | Get with all fields | 1 | 0.928 | 471,627 | 13,277 |
| Large | Get with metadata only | 1 | 0.465 | 249,128 | 6,424 |
| Large | BatchGet with all fields | 8 | 7.858 | 3,826,465 | 110,005 |
| Large | Query with all fields | 8 | 7.647 | 3,829,386 | 110,018 |
| Large | Check update time | 16 | 5.949 | 3,831,374 | 100,752 |
| Large | Apply without index | 16 | 23.103 | 11,061,259 | 248,318 |
| Large | Apply with index update | 16 | 22.883 | 11,854,999 | 250,802 |
| Large | Index rebuild | 64 | 36.323 | 18,596,222 | 454,493 |

The metadata-only mask reduces the data sent to the client. Flashlight still reads the typed Document from Tarp to obtain its key and timestamps.

## Storage

The figures below are bytes for a 64-document dataset. Input body bytes are the sum of serialized MapValue sizes. Tarp live records and selected DATA include keys, timestamps, record framing, and applicable index records. The closed directory column sums file lengths after closing the database.

| Dataset | Index | Input body | Tarp live records | Selected DATA | Closed directory |
| --- | --- | ---: | ---: | ---: | ---: |
| Small | None | 132,144 | 139,626 | 139,864 | 166,448 |
| Small | Compound | 132,144 | 147,060 | 147,630 | 190,598 |
| Large | None | 1,432,320 | 1,439,802 | 1,440,040 | 1,546,576 |
| Large | Compound | 1,432,320 | 1,447,241 | 1,447,816 | 1,574,944 |
