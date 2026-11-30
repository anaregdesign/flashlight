# Query and secondary indexes

Use `Get` for a known document ID, `List` to enumerate a collection by ID, and `Query` to read documents that match a named secondary index. Query returns original JSON bytes and each document's current revision.

## Create and maintain an index

An index belongs to one collection and consists of one to four ordered field descriptors. Each descriptor provides a JSON object path as an array of segments and a scalar type, `string` or `int64`. A path such as `["customer", "country"]` traverses two object keys. `["customer.country"]` selects one key that contains a period.

Enable the Admin API and use an operator identity. The following call uses the `admin_rpc` shell function from the Admin API guide to create a compound index while the Server is running. [Admin API examples](admin.md#inspect-the-service-and-run-maintenance)

```sh
response=$(admin_rpc StartIndexCreation '{
  "requestId":"orders-status-created-v1",
  "index":{"collection":"orders","name":"by_status_created","fields":[
    {"path":["status"],"type":"INDEX_FIELD_TYPE_STRING"},
    {"path":["created_at_ms"],"type":"INDEX_FIELD_TYPE_INT64"}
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

An entry requires a value of the declared type in every field. Missing fields, `null`, arrays, objects, wrong types, and out-of-range int64 values leave the document outside the index. Integer fields accept base-10 JSON integer literals, including the signed 64-bit endpoints. Fractions and exponential notation are excluded. Strings use exact, case-sensitive UTF-8 byte order. A collection supports eight ready indexes, field paths are limited to 32 segments and 1 KiB of path bytes, and each indexed string is limited to 1 KiB after JSON decoding. An oversized string in a complete tuple fails an `Apply` batch if it violates a ready index. Incompatibility with an unpublished index can fail the index job while a document write succeeds.

Each server mutation commits the document and affected index entries in the same Tarp batch. Backup and restore carry index definitions and entries together with the documents. After restore, check a representative Query before reopening traffic. The backup verifier reports live Tarp keys, which include index entries and metadata.

## Run a query

Specify equality operands in the order of the leading index fields. Supply an optional range for the next field, using an inclusive lower bound, an exclusive upper bound, or both. A query needs at least one equality operand or a range. A range on the first field uses an empty equality prefix. The following example queries `pending` orders with a timestamp in the specified interval. Use an authorized Document API certificate and key. Protobuf represents int64 operands as strings in Connect JSON.

```sh
curl --fail-with-body -sS --cacert ./server-ca.pem \
  --cert ./orders.pem --key ./orders-key.pem \
  https://localhost:8080/flashlight.v1.DocumentService/Query \
  -H 'Content-Type: application/json' \
  -d '{"collection":"orders","index":"by_status_created","equalPrefix":[{"stringValue":"pending"}],"nextRange":{"lower":{"int64Value":"1722470400000"},"upper":{"int64Value":"1722556800000"}},"pageSize":25}'
```

In the Go SDK, call `client.Query(ctx, *flashlightv1.QueryRequest)`. Even an equality-only prefix searches the named index, so it excludes documents missing an unconstrained suffix field. Create a separate single-field index when those documents must be included in a query by that field. A missing or unready index returns `FAILED_PRECONDITION`.

Results sort by the complete index tuple and then the document ID. Reuse `nextPageToken` with the same collection, index, and predicate to continue. Page size defaults to 50 and permits up to 100 documents. A page can stop before reaching its requested size to stay within the 4 MiB encoded response limit. Each page uses its own snapshot. Updates between pages can move a document across the resume position. Tokens expire when the selected index is rebuilt, dropped, or recreated, and clients discard them after restoring a database.

Use `flashlight_query_index_entries_examined_total` and `flashlight_query_documents_read_total` to measure the work done by Query. The first counter includes the lookahead used to decide whether to issue a continuation token.
