import { create } from "@bufbuild/protobuf";
import * as pb from "./gen/flashlight/v1/document_pb.js";
import { documentMask } from "./mask.js";
import { encodeBody, type Body } from "./values.js";

export interface Key {
  collection: string;
  id: string;
}

/** Preserve all six fractional digits when guarding writes. */
export interface Timestamp {
  seconds: bigint;
  nanos: number;
}

export type Precondition = { exists: boolean } | { updateTime: Timestamp };

export type Operation = { key: Key } & (
  | { type: "put"; body: Body; condition?: Precondition; expireTime?: Timestamp }
  | { type: "patch"; body: Body; mask: readonly string[]; condition?: Precondition }
  | { type: "delete"; condition?: Precondition }
  | { type: "check"; condition: Precondition }
);

export function checkedTime(time: Timestamp | undefined): Timestamp {
  if (!time || typeof time.seconds !== "bigint" ||
      time.seconds < -62135596800n || time.seconds > 253402300799n ||
      !Number.isInteger(time.nanos) || time.nanos < 0 || time.nanos >= 1e9 || time.nanos % 1000 !== 0) {
    throw new TypeError("expected a microsecond timestamp");
  }
  return { seconds: time.seconds, nanos: time.nanos };
}

function precondition(condition: Precondition | undefined): pb.Precondition | undefined {
  if (condition === undefined) return;
  if ("exists" in condition && !("updateTime" in condition) && typeof condition.exists === "boolean") {
    return create(pb.PreconditionSchema, { conditionType: { case: "exists", value: condition.exists } });
  }
  if ("updateTime" in condition && !("exists" in condition)) {
    return create(pb.PreconditionSchema, {
      conditionType: { case: "updateTime", value: checkedTime(condition.updateTime) },
    });
  }
  throw new TypeError("expected exactly one of exists or updateTime");
}

export function encodeOperation(op: Operation): pb.Operation {
  if ("expireTime" in op && op.type !== "put") throw new TypeError("Document TTL requires a full Put");
  const key = op.key;
  const currentDocument = precondition(op.condition);
  switch (op.type) {
    case "put":
    case "patch": {
      const updateMask = op.type === "patch" ? documentMask(op.mask) : undefined;
      const body = encodeBody(op.body);
      const expireTime = op.type === "put" && op.expireTime !== undefined ? checkedTime(op.expireTime) : undefined;
      return create(pb.OperationSchema, {
        key, currentDocument, change: { case: "put", value: { body, updateMask, expireTime } },
      });
    }
    case "delete":
      return create(pb.OperationSchema, { key, currentDocument, change: { case: "delete", value: {} } });
    case "check":
      if (!currentDocument) throw new TypeError("check requires a condition");
      return create(pb.OperationSchema, { key, currentDocument, change: { case: "check", value: {} } });
    default:
      throw new TypeError("unknown operation");
  }
}
