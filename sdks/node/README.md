# Flashlight SDK for Node.js and Bun

Use `flashlight-sdk` to connect to the [Flashlight document store](https://github.com/anaregdesign/flashlight) from a server application. The package ships ES modules and TypeScript declarations. It uses binary Protobuf over ConnectRPC with verified mutual TLS.

| Package | Flashlight Server | Runtimes |
| --- | --- | --- |
| `flashlight-sdk@0.2.0` | `v0.19.0` | Node.js 22+ or Bun 1.3.14 |

Flashlight can introduce breaking changes in every `v0.*.*` release, including patch releases. Pin the version paired with your Server.

## Install

```sh
npm install --save-exact flashlight-sdk@0.2.0
# or
bun add --exact flashlight-sdk@0.2.0
```

To install directly from a Flashlight checkout, run `npm ci && npm pack` in `sdks/node/`. The generated bindings are committed. From your application directory, use the path to the tarball.

```sh
npm install /path/to/flashlight/sdks/node/flashlight-sdk-0.2.0.tgz
# or
bun add /path/to/flashlight/sdks/node/flashlight-sdk-0.2.0.tgz
```

## Create, patch and read a document

Start with a registered namespace named `blog` and a [Document client certificate](https://github.com/anaregdesign/flashlight/blob/main/docs/mutual-tls.md). Set the HTTPS URL to a host named in the Server certificate. Supply PEM strings or bytes. Keep private keys outside your source tree.

```js
import { readFileSync } from "node:fs";
import { Client } from "flashlight-sdk";

const client = new Client({
  baseUrl: "https://flashlight.example.com:8080",
  ca: readFileSync("/certs/server-ca.pem"),
  cert: readFileSync("/certs/client.crt"),
  key: readFileSync("/certs/client.key"),
});
const db = client.namespace("blog");
const key = { collection: "users", id: "001" };
const updateTime = await db.put(key, '{"name":"Aki","visits":9007199254740993}', {
  condition: { exists: false },
});
await db.patch(key, { name: "Aki Tanaka" }, ["name"], { condition: { updateTime } });

const doc = await db.get(key, { mask: ["name", "visits"] });
const visits = doc.fields.visits.kind;
if (visits.case === "integerValue") console.log(doc.key.id, visits.value); // 001 9007199254740993n
```

Each namespace handle shares the client's transport. The Server authorizes the client certificate for all registered namespaces. The example requires a fresh key. A repeated create returns `Code.AlreadyExists`.

Omit `mask` to read all fields or pass `mask: []` for just the key and timestamps. Use `profile.country` for nested fields and `` metadata.`display.name` `` for a literal dot in a field name. The stored `id` field is independent of `doc.key.id`.

## Choose field and index types

Writes accept a JSON object string or a plain JavaScript object. JSON strings preserve numeric literals. Duplicate keys, malformed text and trailing input fail before submission. Reads expose typed Protobuf values through `field.kind.case` and `field.kind.value`.

| Input | Stored type |
| --- | --- |
| JSON integer or JS `bigint` | int64 when possible, then uint64, then exact decimal |
| JSON fraction or exponent | Exact decimal with the original text |
| Safe JS integer, fractional JS number | int64, double respectively. Pass a `bigint` for unsafe integers. |
| `null`, boolean, string, nested object, array | Corresponding Protobuf variant. Date-like strings remain strings. |
| `uint64(1n)`, `double(1)`, `decimal("1.20")` | Explicit unsigned integer, double, decimal |
| `date(2026, 12, 20)`, `timestamp(1700000000n, 123456789)` | Gregorian date, Unix seconds and nanoseconds |

Import the five helper functions from `flashlight-sdk`. Index operands use the same scalar conversions. The types must match the index definition. Server-assigned times are `{ seconds: bigint, nanos: number }`. Keep both parts when checking a document version. Converting to a JS `Date` loses microseconds.

## Read batches and pages

`await db.batchGet([key, key], { mask: ["name"] })` preserves request order and duplicates. Each result has a `key` and an optional `document`. A missing key has no document. A missing single Get rejects with `Code.NotFound`.

For an index on status and price, the following query selects open orders with a decimal price in the interval [10, 20).

```js
import { decimal } from "flashlight-sdk";

let pageToken = "";
do {
  const page = await db.query({
    collection: "orders",
    index: "by_status_price",
    equalPrefix: ["open"],
    nextRange: { lower: decimal("10"), upper: decimal("20") },
    pageSize: 20,
    pageToken,
  });
  for (const order of page.documents) console.log(order.key.id);
  pageToken = page.nextPageToken;
} while (pageToken);
```

`db.list("orders", { pageSize: 20, pageToken })` pages in ID order. Follow nonempty tokens even on short or empty pages. Batch reads and successive pages have no shared snapshot guarantee. For asynchronous indexes set `allowEventual: true` on queries. With counting enabled, `await db.count("orders", "by_status", ["open"])` returns an eventually consistent `bigint` for a complete tuple.

## Commit a batch

```js
await db.apply([
  { type: "check", key, condition: { updateTime: doc.updateTime } },
  { type: "put", key: { collection: "notes", id: "001" }, body: { author: key.id } },
  { type: "delete", key: { collection: "drafts", id: "001" } },
]);
```

Put replaces the body. Patch changes only selected fields and deletes selected fields missing from the body. An empty patch mask advances the timestamp without changing fields. The batch form uses `{ type: "patch", key, body, mask, condition }`. A single deletion uses `await db.delete(key, { condition: { exists: true } })`.

Apply accepts 1–32 operations with distinct keys. The entire batch must fit one Hitch transaction. It returns a shared update time for puts and patches, or `undefined` when there are none. Compare update times only for the same key.

RPC failures throw `ConnectError`. Import it with `Code` and `isCommitOutcomeUnknown` from the package. The helper detects an explicit unknown outcome from the Server. A timeout or lost response can also leave a write uncertain. Reconcile state before another write. The SDK never retries a write automatically. Unary calls default to 20 seconds. Use `signal` and `timeoutMs` in call options (in the query object for Query).

## Consume changes

Configure the [change feed and certificate Group](https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md) first. Use a distinct consumer name per worker. Implement `persistOnce` to deduplicate by event ID and commit the effect durably.

```js
async function consume(db, persistOnce, signal) {
  const sub = { consumer: "worker-1", partition: 0 };
  for await (const frame of db.watchChanges(sub, { signal })) {
    if (frame.changes.length === 0) continue;
    for (const change of frame.changes) await persistOnce(change.eventId, change);
    await db.ackChanges(sub, frame.ackToken, { signal });
  }
}
```

Watch has no default deadline. Empty deliveries indicate readiness or liveness. Only acknowledge a complete, durably processed delivery. Failed processing or a lost ACK can cause redelivery. Set `requireOrigin: true` only on Group creation to require full history. On interruption, reopen the stream at the Group's durable position. On `Code.OutOfRange`, stop and reconcile the retention gap first.

## Develop from a checkout

From `sdks/node/`, run `npm ci`, `npm run generate`, `npm run build`, `npm test`, `npm run test:bun` and `npm run test:package`. Generation uses Buf and the shared schema under `pb/`. The package test installs the tarball in a fresh project, type-checks its consumer and calls a Go Connect fixture over mTLS on both runtimes.

Maintainers publish from `main` with the [TypeScript SDK workflow](https://github.com/anaregdesign/flashlight/actions/workflows/sdk-js.yml). Enter the exact package version without a `v` prefix and enable `publish` to release the tested archive. The workflow compares the public tarball with the tested one and installs the package from npm on both runtimes.

The SDK uses the MIT license. The generated Google Date binding includes Google's Apache 2.0 notice. See `LICENSE-APACHE`.
