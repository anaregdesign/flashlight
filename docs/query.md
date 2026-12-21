# Query and secondary indexes

Use `Get` for a known document ID, `List` to enumerate a collection by ID, and `Query` to read documents that match a named secondary index. Query returns typed Document fields and each document's creation and update times.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Query RPCs, secondary index definitions and encodings, and page tokens can change in every release.

## Declare indexes at initialization

An index belongs to one collection and consists of one to four ordered field descriptors. Each descriptor provides a map path as an array of segments and a scalar type. The supported types are string, signed and unsigned 64-bit integer, finite double, exact decimal, boolean, calendar date, timestamp, and explicit null. A path such as `["customer", "country"]` traverses two object keys. `["customer.country"]` selects one key that contains a period.

Supply a JSON array in `FLASHLIGHT_INDEXES` when initializing a dedicated, empty Keyspace. This example declares a compound index. Configure the [Hitch connection](configuration.md#hitch-connection) before running the initializer.

```sh
FLASHLIGHT_HITCH_KEYSPACE=shop FLASHLIGHT_INDEXES='[{"collection":"orders","name":"by_status_created","fields":[
  {"path":["status"],"type":"string"},
  {"path":["created_at"],"type":"timestamp"}
]}]' flashlight-init
```

The catalog is immutable. The Server loads index definitions at startup. There is no online create, rebuild, or drop API. To change the catalog, initialize another Keyspace, transfer documents through the Document API, validate the indexes, and cut over explicitly. Keep the source intact. See [Administration](admin.md).

An entry requires a value of the declared type in every field. Paths traverse maps, and only scalar values can complete a tuple. Initialization rejects duplicate paths and pairs where one path is an ancestor of another. Missing fields, arrays, maps, and other scalar kinds leave the document outside the index. For an SDK JSON write, `12` produces a signed integer that can enter an `int64` index. `12.0` produces an exact decimal. Use a typed write to populate `date` and `timestamp` fields. A `null` index includes only explicit null values. [JSON and typed writes](service-client-release.md#write-and-patch-with-json)

Strings use case-sensitive UTF-8 byte order. Booleans sort false before true. Dates sort by calendar day and timestamps by instant. Decimal comparisons are exact, so decimal literals `1.0` and `1e0` sort together. The +0 and −0 representations of a double also sort together.

A collection supports eight indexes. A field path has one to 32 segments totaling at most 1,024 UTF-8 bytes, as in a document mask. An indexed string or decimal literal is limited to 1 KiB. A value exceeding the limit in a complete tuple rejects the enclosing Apply.

Every qualifying row contains the full typed Document. With the synchronous default, updates refresh rows even when the indexed values do not change. Moving a tuple removes its old row in the same transaction as the primary mutation. Extra copies and deletes count against the [Hitch transaction budget](database-design.md#storage-engine-boundary). Projection reduces API response bytes, not the covering value read from Hitch. The [restore check](operations.md#restore-drill-and-cutover) should include Query as well as Get.

### Asynchronous indexes and Count

Set `"async":true` only on collections enrolled in the [change feed](changes.md#initialize-and-run). The primary write still validates tuple shape and size. The worker updates covering rows later. Query requires `allowEventual: true` (`AllowEventual: true` in Go) on every asynchronous page and returns `FAILED_PRECONDITION` without it. A result can still include a deleted document or its previous fields. Verify current state through Get and use primary write preconditions.

Add `"count":true` to an asynchronous definition to materialize counts. Count takes exactly one complete, correctly typed tuple, including all suffix fields. It counts matching projected documents across all pages. No range or partial prefix is allowed. An index without a materialized count returns `FAILED_PRECONDITION`. Count and Query may observe different worker progress. See [Go examples](changes.md#query-and-count).

## Run a query

Specify equality operands in the order of the leading index fields. Supply an optional range for the next field, using an inclusive lower bound, an exclusive upper bound, or both. A query needs at least one equality operand or a range. A range on the first field uses an empty equality prefix. The following example queries `pending` orders with a timestamp in the specified interval. Use an authorized Document API certificate and key. In Connect JSON, timestamps use RFC 3339 strings and signed or unsigned 64-bit integer operands use decimal strings.

When both bounds are present, compare them using the declared field's scalar ordering, not their wire representations. For example, decimal `1.0` and `1e0` are equal. A valid half-open interval with equal bounds returns no documents and no continuation without scanning Hitch. A lower bound greater than the upper bound returns `INVALID_ARGUMENT`. Normal input and type validation still applies; an empty interval has no valid nonempty page token.

```sh
curl --fail-with-body -sS --cacert ./server-ca.pem \
  --cert ./orders.pem --key ./orders-key.pem \
  https://localhost:8080/flashlight.v1.DocumentService/Query \
  -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' \
  -d '{"database":"shop","collection":"orders","index":"by_status_created","equalPrefix":[{"stringValue":"pending"}],"nextRange":{"lower":{"timestampValue":"2024-08-01T00:00:00Z"},"upper":{"timestampValue":"2024-08-02T00:00:00Z"}},"pageSize":25}'
```

Start the Server with `FLASHLIGHT_DATABASES='["shop"]'`. In the Go SDK, select `client := connection.Database("shop")`, then call `client.Query(ctx, sdk.Query{...})` with typed `sdk.Scalar` operands. The [Go example](service-client-release.md#query-and-apply-update-time-checks) uses `sdk.Range` with an exclusive `sdk.Scalar_IntegerValue` upper bound. Even an equality-only prefix searches the named index, so it excludes documents missing an unconstrained suffix field. Declare a separate single-field index when those documents must be included in a query by that field. A missing index returns `FAILED_PRECONDITION`.

Set `sdk.Query.Mask` to a mask such as `sdk.DocumentMask{"status", "created_at"}` to return just those fields. In Connect JSON, the equivalent is `"mask":{"fieldPaths":[{"segments":["status"]},{"segments":["created_at"]}]}`. An omitted mask returns all fields. An explicit empty mask returns only the key and timestamps. A different mask can change the page boundary when the encoded response reaches its size limit. [Field masks](database-design.md#field-masks)

Results sort by the complete index tuple and then the document ID. Reuse `nextPageToken` with the same database, collection, index, and predicate in the same Keyspace and manifest. Page size defaults to 50 and permits up to 100 documents. A shard boundary or response byte budget can end a page early. Follow nonempty tokens even if a page is short; a continuation may lead to an empty final page. Each nonempty page reads one shard at one point in time. Updates between pages can move a document across the resume position. Discard tokens on cutover or restore; they are not a snapshot or an authorization credential.

Use `flashlight_query_index_entries_examined_total` for covering records received from Hitch and `flashlight_query_documents_read_total` for records sent through the covering document decoder. `flashlight_query_document_bytes_read_total` counts their encoded bytes before projection.
