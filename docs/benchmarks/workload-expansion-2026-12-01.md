# Historical workload expansion, December 1, 2026 (Tarp)

These are Tarp measurements, not a Hitch baseline. Use the [current runner](../../benchmarks/README.md) for new Hitch captures.

The benchmark suite adds BatchGet enrichment with stale and repeated references, bounded indexed exports with a nested field mask, and rolling retention with an atomic create and delete. Collection scans use one-row and 25-row pages. The controls also cover unique BatchGet keys, serial retention, full indexed export, and overlapping inventory transactions.

## Environment

Docker Desktop ran Linux arm64 containers with four Server CPUs and two SDK CPUs. Each run used a fresh database, an HTTP admission limit of 32, a 128 MiB Tarp value cache, and a 256 MiB DATA segment target. The Server images used Tarp `v0.17.1-0.20261130154712-89a7fc326201`. The comparison used the same Linux SDK executable, three seconds of warmup, and ten seconds of measured load per run. Run durations include the drain of requests already in progress.

The matched comparison used instrumented baseline [`b37d955`](https://github.com/anaregdesign/flashlight/tree/b37d955f789cae2bd1af652f7137525ba569e7c6) and Server candidate [`41f3d2a`](https://github.com/anaregdesign/flashlight/tree/41f3d2a2397949b8cbdfec5bb56788f1d7ef8ba1). The uninstrumented `70490e8` pilot identified the List lookahead. The [original matrix runner](https://github.com/anaregdesign/flashlight/blob/41f3d2a2397949b8cbdfec5bb56788f1d7ef8ba1/benchmarks/workload_matrix.py) records image IDs, the SDK SHA-256, each profile's arguments, scrape health, and the before and after samples.

## What the metrics measure

| Workload | Read alongside client goodput and p95 |
| --- | --- |
| BatchGet | `flashlight_batch_get_keys_total` with `kind` values `requested`, `duplicate`, `found`, and `missing` on successful calls. Compare `requested - duplicate` with physical `flashlight_storage_read_work_total{operation="BatchGet"}` in error-free intervals. |
| Collection scan | Divide `flashlight_storage_read_work_total{operation="List"}` by `flashlight_list_documents_returned_sum`. Compare the List `scan` phase and allocations per returned document. |
| Apply | `flashlight_storage_apply_group_stops_total`, queue wait, logical requests per physical commit, and Tarp CURRENT publication. The `previous_document_read`, `index_changes`, `record_encode`, and `pack_commit` phases separate preparation costs. Group selection can include requests that fail before commit. |
| Indexed export | `flashlight_query_document_bytes_read_total` and Query `value_fetch`, `document_decode`, and `document_validate` phase sums. They partition `document_read`. `value_fetch` includes typed key preparation and codec dispatch. |

## Measured improvements

| Workload | Successful RPCs/s before → after | Client p95 before → after | Prometheus work before → after |
| --- | ---: | ---: | --- |
| Rolling retention, eight workers | 966 → 3,154 | 12.06 → 4.98 ms | 1.00 → 4.00 logical requests per Tarp commit. |
| Projected BatchGet with repeated references | 8,014 → 9,750 | 2.62 → 2.23 ms | 32.00 → 16.51 lookup attempts per request. |
| List, one document per page | 13,697 → 14,536 | 1.02 → 0.98 ms | 2.00 → 1.00 decoded candidates per returned document. |

- Retention submitted two document mutations per request and kept the live key count constant. Mean queue wait fell from 6.96 to 0.98 ms. Allocations increased from 144,964 to 153,609 B/request. The trials observed zero unlinked bytes, so they characterize foreground commits under steady live size. [#70](https://github.com/anaregdesign/flashlight/issues/70)
- BatchGet's 32 response slots, including missing and repeated references, still reconciled exactly. Server allocations fell from 358,452 to 200,685 B/RPC. Reuse ends when the response completes. [#71](https://github.com/anaregdesign/flashlight/issues/71)
- List allocations fell from 55,078 to 34,025 B/RPC for one-row pages. The successor-key probe uses the same snapshot as the page. The byte budget still checks the encoded size of each projected result considered for the page. [#69](https://github.com/anaregdesign/flashlight/issues/69)

Unique-key BatchGet stayed at 32 storage lookups per request. This control observed 7,476 → 7,917 successful requests/s and about 1% more allocations per direct RPC. List at 25 rows/page observed 3,677 → 3,730 requests/s with 3.54 ms p95 in both runs. Serial retention used one logical request per physical commit in both runs. These are single paired trials on a local host.

The overlapping transaction control averaged 1.05 logical requests per commit after the change. `key_overlap` stopped 15,324 candidate groups, and the fraction of client transactions that exhausted their retries was 19.7% before and 19.3% after. Successful transaction throughput was 794 → 837/s. SDK retries account for the higher raw RPC counts in this profile.

A 20-second retention pair with a 16 MiB segment target also exercised rotation and reclamation. Successful requests increased from 966 to 2,971/s and p95 fell from 12.06 to 6.82 ms. The baseline and candidate recorded two and five rotations, respectively. Tarp unlinked 34.05 and 90.34 MiB, and the live key count stayed constant. The candidate processed more replacements during the same interval.

## Indexed export

On the instrumented baseline, the projected and full exports both averaged 20 returned rows per page, with no Tarp value-cache misses. The nested field mask reduced HTTP response bytes from 8,503 to 218 per row. Both variants delivered about 8,494 stored bytes per row to the codec. The projected read phase averaged 0.241 ms/page, of which 0.120 ms was decode, 0.046 ms was semantic validation, and 0.075 ms was the remainder of typed value delivery. [Flashlight #66](https://github.com/anaregdesign/flashlight/issues/66#issuecomment-7285714794) · [Tarp #216](https://github.com/anaregdesign/tarp/issues/216)

In the matched code comparison, projected export observed 7,774 → 7,651 successful pages/s. Both images delivered 8,493 stored bytes/row and averaged 0.305 ms/page in the combined document-read and page phases.
