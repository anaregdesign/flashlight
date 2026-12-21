import assert from "node:assert/strict";
import test from "node:test";
import { fromBinary, toBinary } from "@bufbuild/protobuf";
import { MapValueSchema } from "../dist/gen/flashlight/v1/document_pb.js";
import { date, decimal, double, encodeBody, encodeScalar, timestamp, uint64 } from "../dist/values.js";

function roundTrip(body) {
  return fromBinary(MapValueSchema, toBinary(MapValueSchema, encodeBody(body))).fields;
}

test("JSON numbers retain literal precision and signedness across the wire", () => {
  const fields = roundTrip(`{"numbers":[-0,-9223372036854775808,9223372036854775807,
    9223372036854775808,18446744073709551615,18446744073709551616,-9223372036854775809,
    1.2300000000000000001,1E+9999],"day":"2025-01-01"}`);
  assert.deepEqual(fields.numbers.kind.value.values.map(item => item.kind), [
    { case: "integerValue", value: 0n },
    { case: "integerValue", value: -(1n << 63n) },
    { case: "integerValue", value: (1n << 63n) - 1n },
    { case: "unsignedIntegerValue", value: 1n << 63n },
    { case: "unsignedIntegerValue", value: (1n << 64n) - 1n },
    { case: "decimalValue", value: "18446744073709551616" },
    { case: "decimalValue", value: "-9223372036854775809" },
    { case: "decimalValue", value: "1.2300000000000000001" },
    { case: "decimalValue", value: "1E+9999" },
  ]);
  assert.equal(fields.day.kind.case, "stringValue");
});

test("document fields and index operands share the same typed scalar conversion", () => {
  const values = [
    null, "🌏", false, 3, 9007199254740993n, 1n << 63n, 1n << 64n, 1.5,
    uint64(2n), double(1), decimal("1.0"), date(4, 2, 29), timestamp(-1n, 987654321),
  ];
  const nested = roundTrip({ items: values.map(value => ({ value })) }).items.kind.value.values;
  const kinds = nested.map(item => item.kind.value.fields.value.kind);
  assert.deepEqual(kinds, values.map(value => encodeScalar(value).value));
  assert.deepEqual(kinds.map(kind => kind.case), [
    "nullValue", "stringValue", "booleanValue", "integerValue", "integerValue",
    "unsignedIntegerValue", "decimalValue", "doubleValue", "unsignedIntegerValue",
    "doubleValue", "decimalValue", "dateValue", "timestampValue",
  ]);
  assert.equal(kinds.at(-1).value.nanos, 987654321);
});

test("literal keys survive JSON and object writes", () => {
  const json = '{"__proto__":{"constructor":true},"toString":null,"":"x","kind":{"case":"dateValue"}}';
  for (const input of [json, JSON.parse(json)]) {
    const fields = roundTrip(input);
    assert.ok(Object.hasOwn(fields, "__proto__"));
    assert.equal(fields.__proto__.kind.value.fields.constructor.kind.value, true);
    assert.equal(fields.toString.kind.case, "nullValue");
    assert.equal(fields[""].kind.value, "x");
    assert.equal(fields.kind.kind.case, "mapValue");
  }
});

test("JSON requires one object, unique decoded keys and valid Unicode", () => {
  for (const bad of [
    "", "[]", "null", "true", "1", '"x"', "{} {}", "{/*bad*/}", '{"a":1,}', '{"a":01}',
    '{"a":1,"a":1}', '{"a":[{"x":0,"\\u0078":1}]}', '{"\\ud800":1}', '{"a":"\\udc00"}',
  ]) {
    assert.throws(() => encodeBody(bad), undefined, bad);
  }
});

test("unsupported or imprecise JavaScript values fail before RPC", () => {
  for (const bad of [
    undefined, NaN, Infinity, Number.MAX_SAFE_INTEGER + 1, "\ud800", new Date(), new Map(),
    new Uint8Array(1), Array(1), () => {}, { [Symbol("key")]: true },
  ]) {
    assert.throws(() => encodeBody({ bad }), TypeError);
  }
  for (const invalid of [
    () => uint64(-1n), () => uint64(1n << 64n), () => uint64(1), () => double(NaN),
    () => decimal("01"), () => decimal(1), () => decimal("1e"), () => date(2001, 2, 29),
    () => date(0, 1, 1), () => timestamp(1n, 1e9), () => timestamp(253402300800n),
    () => encodeScalar({}), () => encodeBody({ ["\ud800"]: 0 }),
  ]) {
    assert.throws(invalid, TypeError);
  }
});

test("nesting includes the root map and stops at the server limit", () => {
  let item = 1;
  for (let i = 1; i < 32; i++) item = [item];
  for (const body of [{ item }, JSON.stringify({ item })]) assert.doesNotThrow(() => encodeBody(body));
  const cycle = {};
  cycle.cycle = cycle;
  for (const body of [cycle, { more: { item } }, JSON.stringify({ more: { item } })]) {
    assert.throws(() => encodeBody(body), /depth/);
  }
});
