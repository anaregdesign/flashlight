import {
  Client, type ClientOptions, type Key, type Operation, type Timestamp,
  date, decimal, double, timestamp, uint64,
} from "flashlight-sdk";

async function example(options: ClientOptions, key: Key, signal: AbortSignal) {
  const db = new Client(options).namespace("blog");
  const updateTime: Timestamp = await db.put(key, {
    visits: 1n, rating: double(4), balance: decimal("1.10"), id: uint64(15n),
    birth: date(2000, 2, 29), seen: timestamp(1700000000n, 123456789),
    profile: { active: true, tags: ["new", null] },
  }, { signal, condition: { exists: false } });
  const batch: Operation[] = [
    { type: "patch", key, body: '{"name":"Aki"}', mask: ["name"], condition: { updateTime } },
  ];
  await db.apply(batch, { timeoutMs: 5000 });
  const doc = await db.get(key, { mask: ["visits"] });
  const visits = doc.fields.visits.kind;
  if (visits.case === "integerValue") {
    const value: bigint = visits.value;
    await db.query({ collection: key.collection, index: "by_visits", nextRange: { lower: value } });
  }
  const sub = { consumer: "worker", partition: 0 };
  for await (const frame of db.watchChanges(sub, { signal })) {
    if (frame.changes.length) return db.ackChanges(sub, frame.ackToken);
  }
  // @ts-expect-error A check without a precondition cannot protect the batch.
  await db.apply([{ type: "check", key }]);
}
