# Measuring asynchronous projection throughput

[Issue #93](https://github.com/anaregdesign/flashlight/issues/93) compares the projection workers on a common Hitch release. Use the dependencies listed in [the workload guide](README.md). Run on a local Docker engine with quiet neighbors, keeping the resource limits and Store image fixed. Start from a clean checkout containing this harness. Keep results outside the checkout.

```sh
set -e
results=$(mktemp -d)
benchmarks/projection.sh 83558805bbc19d98b607e688f0c9ce84cbd71868 \
    >"$results/baseline.csv" 2>"$results/baseline.log"
benchmarks/projection.sh \
    >"$results/candidate.csv" 2>"$results/candidate.log"
```

Repeat with the opposite order to check variability. Include failed runs and any worker warnings. Compare the same row across builds. Discard warmup from performance summaries. A valid run must exit successfully, finish every case and verify all expected keys. The script mounts only disposable credentials and a static Linux test binary. It starts three mTLS Store voters with separate volumes on one private bridge. By default each has two CPUs. A four-CPU container runs the document Service and the real projection loop with separate Hitch clients. The two processes of a network deployment are represented by Go routines within that container. This isolates projection work from external Document RPC costs. One host does not establish independent-host capacity or failover behavior.

With an argument the script extracts that revision's server sources and overlays the checkout's benchmark, `server/go.mod` and `server/go.sum`. With no argument it copies the working server tree. Both use the checkout's fixture and pinned Store image. This isolates application changes including projection batching, subscription and ACK behavior. It does not compare the complete published release stacks. The log records the ref, overlaid server tree digest, Go build information and Docker limits.

## Cases and interpretation

The [workload](../server/internal/hitchstore/projection_benchmark_test.go) updates a different set of IDs for each row in a single initialized Keyspace. IDs span both sides of the primary split. There is one counted asynchronous index on a string field, one protected Group, one partition and one worker. Each successful Put produces a publication. The client sends synchronous Apply calls of 16 documents except for the one-key and `single` cases, which send one document at a time. Key counts are actual distinct documents touched. Several cases deliberately revisit documents and move them between tuples.

- `one`, `cycle16`, `cycle64`, `cycle192`, `cycle1024` and `cycle10000` use round-robin IDs and four shared count tuples. The two largest cases insert each document once.
- `single` covers the same 192 IDs and number of writes as `cycle192` with individual requests.
- `hot_count` and `spread` contrast one shared tuple with 192 tuples for 192 documents.
- `skew` sends twelve updates per batch to the same twelve IDs and distributes the other four across 180 IDs.

A burst ends at 256 events or the end of the case. After each burst the harness samples Inspect until **both** the Topic end and durable Group cursor equal the total number of successful publications. This accounts for events still in the Outbox. The observer sleeps 10 ms between incomplete reads, which adds sampling uncertainty and some read load. After each case it verifies every final covering row, latest value, absence of duplicates and exact Count for each tuple through paginated Query and Count. It fails on a missing row, an unexpected position, an unresolved commit or any failed application call.

- `events_s` divides successful document writes by total burst time through observed ACK. It includes source work, Relay, projection, ACK and drain. A worker may combine multiple updates to the same document.
- `elapsed_ms` sums burst durations and excludes subsequent correctness checks. `drain_ms` sums the interval from final Apply return to observed ACK across those bursts. Neither is a per-event percentile.
- `apply_p95_ms` and `apply_p99_ms` use nearest rank over foreground Apply calls. With few calls these can both be the maximum. `committed`, `not_applied` and `unknown` count foreground Hitch Apply attempts, including any retry after a definitive conflict. They exclude worker transactions. A worker deferral is recorded in the log.
