# Query and secondary indexes

Use `Get` for a known document ID, `List` to enumerate a collection by ID, and `Query` to read documents that match a named secondary index. Query returns typed Document fields and each document's creation and update times.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Query RPCs, secondary index definitions and encodings, and page tokens can change in every release.

## Create and maintain an index

An index belongs to one collection and consists of one to four ordered field descriptors. Each descriptor provides a map path as an array of segments and a scalar type. The supported types are string, signed and unsigned 64-bit integer, finite double, exact decimal, boolean, calendar date, timestamp, and explicit null. A path such as `["customer", "country"]` traverses two object keys. `["customer.country"]` selects one key that contains a period.

Enable the Admin API and use an operator identity. The following call uses the `admin_rpc` shell function from the Admin API guide to create a compound index while the Server is running. [Admin API examples](admin.md#inspect-the-service-and-run-maintenance)

```sh
response=$(admin_rpc StartIndexCreation '{
  "requestId":"orders-status-created-v1",
  "index":{"collection":"orders","name":"by_status_created","fields":[
    {"path":{"segments":["status"]},"type":"INDEX_FIELD_TYPE_STRING"},
    {"path":{"segments":["created_at"]},"type":"INDEX_FIELD_TYPE_TIMESTAMP"}
  ]}
}')
operation_id=$(printf '%s\n' "$response" | jq -er '.operation.id')
admin_rpc GetOperation "$(jq -nc --arg id "$operation_id" '{operationId: $id}')"
admin_rpc ListIndexes '{}'
```

Wait for `GetOperation` to report `OPERATION_STATE_SUCCEEDED` before using a newly created index. Creation and rebuild scan existing documents in bounded batches and incorporate committed writes before publishing the complete generation. A rebuild serves the previous generation until the new one is ready. Supply the same `collection` and `name` plus a fresh `requestId` to `StartIndexRebuild` or `StartIndexDrop`. Drop makes the index unavailable before reclaiming its entries. Allow capacity for the new generation while building and for obsolete entries until Tarp reclaims disk space.

If a job is interrupted, inspect both its operation record and the ready catalog before deciding whether to retry with a new request ID. A retried build removes any unpublished generation before backfilling again. When the Server is stopped, mount the data volume writable so `flashlight-list-indexes` can acquire the database lease. [Offline tool settings](configuration.md#database-and-recovery-tools)

```sh
docker run --rm --entrypoint /usr/local/bin/flashlight-list-indexes \
  --mount type=volume,source=flashlight-data,target=/data "$image"
```

An entry requires a value of the declared type in every field. Paths traverse maps, and only scalar values can complete a tuple. Index creation rejects duplicate paths and pairs where one path is an ancestor of another. Missing fields, arrays, maps, and other scalar kinds leave the document outside the index. For an SDK JSON write, `12` produces a signed integer that can enter an `INT64` index. `12.0` produces an exact decimal. Use a typed write to populate fields declared as calendar dates or timestamps. A null index includes only explicit null values. [JSON and typed writes](service-client-release.md#write-and-patch-with-json)

Strings use case-sensitive UTF-8 byte order. Booleans sort false before true. Dates sort by calendar day and timestamps by instant. Decimal comparisons are exact, so decimal literals `1.0` and `1e0` sort together. The +0 and −0 representations of a double also sort together.

A collection supports eight ready indexes. A field path has one to 32 segments totaling at most 1,024 UTF-8 bytes, as in a document mask. An indexed string or decimal literal is limited to 1 KiB. A value that exceeds the limit in a complete tuple fails an `Apply` batch if it violates a ready index. Incompatibility with an unpublished index can fail the index job while a document write succeeds.

Each server mutation commits the document and affected index entries in the same Tarp batch. Backup and restore carry index definitions and entries together with the documents. After restore, check a representative Query before reopening traffic. The backup verifier reports live Tarp keys, which can include index entries, index metadata, and the write-time high-water mark once a Put has committed.

## Run a query

Specify equality operands in the order of the leading index fields. Supply an optional range for the next field, using an inclusive lower bound, an exclusive upper bound, or both. A query needs at least one equality operand or a range. A range on the first field uses an empty equality prefix. The following example queries `pending` orders with a timestamp in the specified interval. Use an authorized Document API certificate and key. In Connect JSON, timestamps use RFC 3339 strings and signed or unsigned 64-bit integer operands use decimal strings.

```sh
curl --fail-with-body -sS --cacert ./server-ca.pem \
  --cert ./orders.pem --key ./orders-key.pem \
  https://localhost:8080/flashlight.v1.DocumentService/Query \
  -H 'Content-Type: application/json' \
  -d '{"collection":"orders","index":"by_status_created","equalPrefix":[{"stringValue":"pending"}],"nextRange":{"lower":{"timestampValue":"2024-08-01T00:00:00Z"},"upper":{"timestampValue":"2024-08-02T00:00:00Z"}},"pageSize":25}'
```

In the Go SDK, call `client.Query(ctx, sdk.Query{...})` with typed `flashlightv1.Scalar` operands. Even an equality-only prefix searches the named index, so it excludes documents missing an unconstrained suffix field. Create a separate single-field index when those documents must be included in a query by that field. A missing or unready index returns `FAILED_PRECONDITION`.

Set `sdk.Query.Mask` to a mask such as `sdk.DocumentMask{"status", "created_at"}` to return just those fields. In Connect JSON, the equivalent is `"mask":{"fieldPaths":[{"segments":["status"]},{"segments":["created_at"]}]}`. An omitted mask returns all fields. An explicit empty mask returns only the key and timestamps. A different mask can change the page boundary when the encoded response reaches its size limit. [Field masks](database-design.md#field-masks)

Results sort by the complete index tuple and then the document ID. Reuse `nextPageToken` with the same collection, index, and predicate to continue. Page size defaults to 50 and permits up to 100 documents. A page can stop before reaching its requested size to stay within the 4 MiB encoded response limit. Each page uses its own snapshot. Updates between pages can move a document across the resume position. Tokens expire when the selected index is rebuilt, dropped, or recreated, and clients discard them after restoring a database.

Use `flashlight_query_index_entries_examined_total` and `flashlight_query_documents_read_total` to measure the work done by Query. The first counter includes the lookahead used to decide whether to issue a continuation token.
