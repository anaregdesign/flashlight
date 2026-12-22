import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { createInterface } from "node:readline";
import { after, before, test } from "node:test";
import { Client, Code, ConnectError, isCommitOutcomeUnknown } from "flashlight-sdk";

const key = { collection: "users", id: "001" };
const missing = { ...key, id: "missing" };
const large = 9007199254740993n;
let peer, closed, options, client, db;

before(async () => {
  peer = spawn("go", ["run", "./test/fixture.go"], { stdio: ["pipe", "pipe", "inherit"] });
  closed = once(peer, "close");
  const lines = createInterface({ input: peer.stdout });
  const { value } = await lines[Symbol.asyncIterator]().next();
  assert.ok(value, "Go fixture exited before serving");
  options = JSON.parse(value);
  client = new Client(options);
  db = client.namespace("blog");
}, { timeout: 120_000 });

after(async () => {
  peer.stdin.end();
  const [status] = await closed;
  assert.equal(status, 0);
});

test("mTLS rejects a server outside the configured trust roots", async () => {
  assert.throws(() => new Client({ ...options, baseUrl: "http://localhost" }), TypeError);
  assert.throws(() => new Client({ ...options, cert: "" }), TypeError);
  const untrusted = new Client({ ...options, ca: options.cert }).namespace("blog");
  await assert.rejects(untrusted.get(key), /certificate/i);
});

test("Get sends the namespace and distinguishes absent, empty and selected masks", async () => {
  await assert.rejects(client.namespace("other").get(key), { code: Code.InvalidArgument });
  await assert.rejects(db.get(missing), { code: Code.NotFound });
  const doc = await db.get(key);
  assert.equal(doc.key.id, key.id);
  assert.equal(doc.key.collection, key.collection);
  assert.equal(doc.createTime.seconds, 1700000000n);
  assert.equal(doc.updateTime.nanos, 123456000);
  assert.equal(doc.fields.name.kind.value, "Aki");
  assert.equal(doc.fields.visits.kind.value, large);
  assert.deepEqual(Object.keys((await db.get(key, { mask: [] })).fields), []);
  assert.deepEqual(Object.keys((await db.get(key, { mask: ["name"] })).fields), ["name"]);
});

test("Get honors an aborted signal", async () => {
  await assert.rejects(db.get(key, { signal: AbortSignal.abort() }), { code: Code.Canceled });
});

test("BatchGet retains duplicate and missing keys in order", async () => {
  const results = await db.batchGet([key, missing, key], { mask: ["name"] });
  assert.deepEqual(results.map(r => r.key.id), ["001", "missing", "001"]);
  assert.deepEqual(results.map(r => r.document?.fields.name.kind.value), ["Aki", undefined, "Aki"]);
  assert.deepEqual(Object.keys(results[0].document.fields), ["name"]);
});

test("List and Query follow short pages and Count preserves uint64", async () => {
  const query = {
    collection: "users", index: "by-name", equalPrefix: ["Aki"],
    nextRange: { lower: 1, upper: 2 }, mask: ["name"],
  };
  for (const read of [
    pageToken => db.list("users", { pageSize: 10, mask: ["name"], pageToken }),
    pageToken => db.query({ ...query, pageToken }),
  ]) {
    const page = await read("");
    assert.equal(page.documents[0].key.id, "001");
    assert.deepEqual(Object.keys(page.documents[0].fields), ["name"]);
    assert.equal(page.nextPageToken, "next");
    const last = await read(page.nextPageToken);
    assert.equal(last.nextPageToken, "");
    assert.equal(last.documents.length, 0);
  }
  assert.equal(await db.count("users", "names", ["Aki"]), large);
});

test("Document TTL preserves microseconds in Put and masked reads", async () => {
  const doc = { ...key, id: "ttl" };
  const expireTime = { seconds: 1700000000n, nanos: 123456000 };
  await db.put(doc, { name: "Aki" }, { expireTime });
  assert.deepEqual((await db.get(doc, { mask: [] })).expireTime, expireTime);
  await assert.rejects(db.put(doc, {}, { expireTime: { ...expireTime, nanos: 1 } }), TypeError);
  await assert.rejects(db.apply([{ type: "patch", key: doc, mask: [], body: {}, expireTime }]), TypeError);
});

test("conditional writes preserve timestamps and submit one atomic batch", async () => {
  const doc = { ...key, id: "conditional" };
  const updateTime = await db.put(doc, { name: "Aki" }, { condition: { exists: false } });
  assert.equal(updateTime.seconds, 1700000000n);
  assert.equal(updateTime.nanos, 123456000);
  const patched = await db.patch(doc, { name: "Miki" }, ["name"], { condition: { updateTime } });
  assert.deepEqual(patched, updateTime);
  const applied = await db.apply([
    { type: "check", key: { ...key, id: "guard" }, condition: { exists: true } },
    { type: "put", key, body: '{"visits":9007199254740993}' },
    { type: "delete", key: doc, condition: { updateTime } },
  ]);
  assert.deepEqual(applied, updateTime);
  assert.equal(await db.delete(key, { condition: { updateTime } }), undefined);
});

test("Apply rejects invalid guards and oversized batches before submission", async () => {
  await assert.rejects(db.apply([{ type: "check", key }]), TypeError);
  const batch = Array.from({ length: 33 }, (_, i) => ({ type: "delete", key: { ...key, id: String(i) } }));
  await assert.rejects(db.apply(batch), TypeError);
});

test("an unknown commit outcome retains its Connect detail without replay", async () => {
  assert.equal(isCommitOutcomeUnknown(new ConnectError("offline", Code.Unavailable)), false);
  await assert.rejects(db.put({ ...key, id: "unknown" }, { name: "Aki" }), error =>
    error instanceof ConnectError && error.code === Code.Unavailable && isCommitOutcomeUnknown(error)
  );
});

test("WatchChanges exposes heartbeats, exact offsets and an explicit ACK token", async () => {
  const invalid = { consumer: "test", partition: 131072 };
  await assert.rejects(db.watchChanges(invalid).next(), TypeError);
  await assert.rejects(db.ackChanges(invalid, new Uint8Array([1])), TypeError);
  const sub = { consumer: "test", partition: 131071 };
  const frames = [];
  for await (const frame of db.watchChanges(sub, { timeoutMs: 5000 })) frames.push(frame);
  assert.equal(frames.length, 2);
  const [heartbeat, delivery] = frames;
  assert.equal(heartbeat.changes.length, 0);
  assert.equal(heartbeat.ackToken.length, 0);
  await assert.rejects(db.ackChanges(sub, heartbeat.ackToken), TypeError);
  assert.equal(delivery.nextOffset, large - 1n);
  assert.equal(delivery.endOffset, large);
  assert.equal(delivery.changes[0].key.id, key.id);
  assert.equal(delivery.changes[0].offset, large - 1n);
  assert.deepEqual([...delivery.changes[0].eventId], Array(32).fill(1));
  assert.equal(await db.ackChanges(sub, delivery.ackToken), large);
});

test("WatchChanges reports expired offsets and cancels pending reads", async () => {
  const expired = db.watchChanges({ consumer: "expired", partition: 131071 });
  await assert.rejects(expired.next(), { code: Code.OutOfRange });
  const controller = new AbortController();
  const idle = db.watchChanges({ consumer: "idle", partition: 131071 }, { signal: controller.signal });
  assert.equal((await idle.next()).value.changes.length, 0);
  const pending = idle.next();
  controller.abort();
  await assert.rejects(pending, { code: Code.Canceled });
});

test("Namespace uses the exact logical ASCII spelling", () => {
  for (const name of ["", ".flint", "flashlight.flint", "A", "1a", "a_b", "é", "a ", "a\n", "x".repeat(54), null, ["a"]]) {
    assert.throws(() => client.namespace(name), TypeError);
  }
  for (const name of ["a", "a--b2", "x".repeat(53)]) {
    assert.doesNotThrow(() => client.namespace(name));
  }
});
