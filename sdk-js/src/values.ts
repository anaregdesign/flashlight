import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { visit } from "jsonc-parser";
import * as pb from "./gen/flashlight/v1/document_pb.js";
import { DateSchema } from "./gen/google/type/date_pb.js";

type Kind = Exclude<pb.Scalar["value"], { case: undefined }>;

// A separate class leaves every field name available to ordinary document maps.
class TypedScalar {
  constructor(readonly kind: Kind) {}
}

export type Scalar = string | boolean | bigint | number | null | TypedScalar;
export type Field = Scalar | Fields | readonly Field[];
export type Fields = { readonly [name: string]: Field };
export type Body = string | Fields;

const maxUint64 = (1n << 64n) - 1n;
const maxDepth = 32;

export function uint64(value: bigint): TypedScalar {
  if (typeof value !== "bigint" || value < 0n || value > maxUint64) {
    throw new TypeError("uint64 requires an unsigned 64-bit bigint");
  }
  return new TypedScalar({ case: "unsignedIntegerValue", value });
}

export function double(value: number): TypedScalar {
  if (!Number.isFinite(value)) throw new TypeError("double requires a finite number");
  return new TypedScalar({ case: "doubleValue", value });
}

export function decimal(value: string): TypedScalar {
  if (typeof value !== "string" || !/^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(value)) {
    throw new TypeError("decimal requires a JSON number literal as a string");
  }
  return new TypedScalar({ case: "decimalValue", value });
}

export function date(year: number, month: number, day: number): TypedScalar {
  const check = new Date(0);
  check.setUTCFullYear(year, month - 1, day);
  if (year < 1 || year > 9999 || check.getUTCFullYear() !== year ||
      check.getUTCMonth() + 1 !== month || check.getUTCDate() !== day) {
    throw new TypeError("date requires a valid Gregorian calendar date");
  }
  return new TypedScalar({ case: "dateValue", value: create(DateSchema, { year, month, day }) });
}

export function timestamp(seconds: bigint, nanos = 0): TypedScalar {
  if (typeof seconds !== "bigint" || seconds < -62135596800n || seconds > 253402300799n ||
      !Number.isInteger(nanos) || nanos < 0 || nanos >= 1_000_000_000) {
    throw new TypeError("invalid Protobuf timestamp");
  }
  return new TypedScalar({ case: "timestampValue", value: create(TimestampSchema, { seconds, nanos }) });
}

function unicode(value: string): string {
  if (!value.isWellFormed()) throw new TypeError("unpaired UTF-16 surrogate");
  return value;
}

function scalarKind(value: unknown): Kind {
  if (value instanceof TypedScalar) return value.kind;
  if (value === null) return { case: "nullValue", value: pb.NullValue.NULL };
  switch (typeof value) {
    case "string": return { case: "stringValue", value: unicode(value) };
    case "boolean": return { case: "booleanValue", value };
    case "number":
      if (!Number.isInteger(value)) return double(value).kind;
      if (!Number.isSafeInteger(value)) throw new TypeError("use bigint for unsafe integers");
      return { case: "integerValue", value: BigInt(value) };
    case "bigint":
      if (value >= -(1n << 63n) && value < (1n << 63n)) return { case: "integerValue", value };
      if (value >= 0n && value <= maxUint64) return uint64(value).kind;
      return decimal(value.toString()).kind;
    default: throw new TypeError("unsupported scalar value");
  }
}

export function encodeScalar(value: Scalar): pb.Scalar {
  return create(pb.ScalarSchema, { value: scalarKind(value) });
}

function encodeValue(value: unknown, depth: number): pb.Value {
  if (value === null || typeof value !== "object" || value instanceof TypedScalar) {
    return create(pb.ValueSchema, { kind: scalarKind(value) });
  }
  if (depth >= maxDepth) throw new TypeError("document exceeds maximum nesting depth");
  if (Array.isArray(value)) {
    const values = Array.from(value, item => encodeValue(item, depth + 1));
    return create(pb.ValueSchema, { kind: { case: "arrayValue", value: { values } } });
  }
  return create(pb.ValueSchema, { kind: { case: "mapValue", value: encodeMap(value, depth + 1) } });
}

function encodeMap(value: unknown, depth: number): pb.MapValue {
  if (!value || typeof value !== "object" ||
      (Object.getPrototypeOf(value) !== Object.prototype && Object.getPrototypeOf(value) !== null) ||
      Object.getOwnPropertySymbols(value).length !== 0) {
    throw new TypeError("document maps must be plain objects with string keys");
  }
  const fields = Object.fromEntries(Object.entries(value).map(([name, item]) => [
    unicode(name), encodeValue(item, depth),
  ]));
  return create(pb.MapValueSchema, { fields });
}

// Read raw number tokens before conversion to binary64 and catch repeated keys
// before an object property can be overwritten, including identical values.
function parseJSON(text: string): unknown {
  type Container = Field[] | Record<string, Field>;
  const root: Field[] = [];
  const stack: Container[] = [root];
  let name = "";
  function add(value: Field) {
    const parent = stack.at(-1)!;
    if (Array.isArray(parent)) parent.push(value);
    else {
      if (Object.hasOwn(parent, name)) throw new SyntaxError("duplicate JSON object key");
      parent[name] = value;
    }
  }
  function begin(container: Container) {
    if (stack.length > maxDepth) throw new TypeError("document exceeds maximum nesting depth");
    add(container);
    stack.push(container);
  }
  visit(text, {
    onObjectBegin() { begin(Object.create(null)); },
    onObjectProperty(key) { name = key; },
    onObjectEnd() { stack.pop(); },
    onArrayBegin() { begin([]); },
    onArrayEnd() { stack.pop(); },
    onLiteralValue(value, offset, length) {
      if (typeof value !== "number") return add(value);
      const raw = text.slice(offset, offset + length);
      add(length <= 20 && !/[.eE]/.test(raw) ? BigInt(raw) : decimal(raw));
    },
    onError(_, offset) { throw new SyntaxError(`invalid document JSON at offset ${offset}`); },
  }, { disallowComments: true });
  return root[0];
}

export function encodeBody(body: Body): pb.MapValue {
  return encodeMap(typeof body === "string" ? parseJSON(body) : body, 1);
}
