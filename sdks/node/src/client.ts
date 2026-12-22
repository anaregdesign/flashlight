import { Code, ConnectError, createClient, type Client as RpcClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-node";
import * as pb from "./gen/flashlight/v1/document_pb.js";
import { documentMask } from "./mask.js";
import { checkedTime, encodeOperation, type Key, type Operation, type Precondition, type Timestamp } from "./operations.js";
import { encodeScalar, type Body, type Scalar } from "./values.js";

export interface ClientOptions {
  baseUrl: string;
  /** PEM-encoded server CA bundle, client certificate chain and private key. */
  ca: string | Uint8Array;
  cert: string | Uint8Array;
  key: string | Uint8Array;
}

export interface CallOptions {
  signal?: AbortSignal;
  /** Defaults to 20 seconds for unary calls. A Watch has no default deadline. */
  timeoutMs?: number;
}

export interface ReadOptions extends CallOptions {
  /** Omit for all fields. An empty array requests metadata only. */
  mask?: readonly string[];
}

export interface PageOptions extends ReadOptions {
  pageSize?: number;
  pageToken?: string;
}

export interface Query extends PageOptions {
  collection: string;
  index: string;
  equalPrefix?: readonly Scalar[];
  /** Inclusive lower and exclusive upper bound on the next index field. */
  nextRange?: { lower?: Scalar; upper?: Scalar };
  allowEventual?: boolean;
}

export interface Document {
  key: Key;
  fields: Record<string, pb.Value>;
  createTime: Timestamp;
  expireTime?: Timestamp;
  updateTime: Timestamp;
}

export interface BatchGetResult {
  key: Key;
  /** Absent when this key was missing. */
  document?: Document;
}

export interface Page {
  documents: Document[];
  nextPageToken: string;
}

export interface WriteOptions extends CallOptions {
  condition?: Precondition;
}

export interface Subscription {
  consumer: string;
  partition: number;
  /** Require complete history when creating a new Group. */
  requireOrigin?: boolean;
}

export type Delivery = pb.WatchChangesResponse;

/** Only identifies an explicit Server detail. A lost response can also leave the outcome unknown. */
export function isCommitOutcomeUnknown(error: unknown): boolean {
  return error instanceof ConnectError && error.code === Code.Unavailable &&
    error.findDetails(pb.CommitOutcomeUnknownSchema).length > 0;
}

function pem(data: string | Uint8Array): string | Buffer {
  if (!data?.length) throw new TypeError("expected a nonempty PEM credential");
  return typeof data === "string" ? data : Buffer.from(data);
}

type DocumentService = RpcClient<typeof pb.DocumentService>;

/** One verified mTLS transport shared by the selected namespaces. */
export class Client {
  readonly #rpc: DocumentService;

  constructor({ baseUrl, ca, cert, key }: ClientOptions) {
    const url = new URL(baseUrl);
    if (url.protocol !== "https:" || url.username || url.password || url.search || url.hash) {
      throw new TypeError("baseUrl must be an HTTPS URL without credentials, query or fragment");
    }
    const transport = createConnectTransport({
      baseUrl: url.href.replace(/\/+$/, ""),
      httpVersion: "1.1",
      nodeOptions: { ca: pem(ca), cert: pem(cert), key: pem(key), rejectUnauthorized: true },
      useBinaryFormat: true,
      readMaxBytes: 4 << 20,
      writeMaxBytes: 4 << 20,
      defaultTimeoutMs: 20_000,
    });
    this.#rpc = createClient(pb.DocumentService, transport);
  }

  namespace(name: string): Namespace {
    if (typeof name !== "string" || name.length > 53 || !/^[a-z][a-z0-9-]*$/.test(name)) throw new TypeError("valid namespace name is required");
    return new Namespace(this.#rpc, name);
  }
}

function readMask({ mask }: ReadOptions) {
  return mask === undefined ? undefined : documentMask(mask);
}

function keyOf(key?: pb.DocumentKey): Key {
  if (!key?.collection || !key.id) throw new Error("missing document key");
  return { collection: key.collection, id: key.id };
}

function decodeDocument(doc?: pb.Document): Document {
  if (!doc) throw new Error("missing document");
  const createTime = checkedTime(doc.createTime);
  const updateTime = checkedTime(doc.updateTime);
  if (createTime.seconds > updateTime.seconds ||
      (createTime.seconds === updateTime.seconds && createTime.nanos > updateTime.nanos)) {
    throw new Error("document creation time follows update time");
  }
  const result: Document = { key: keyOf(doc.key), fields: doc.fields, createTime, updateTime };
  if (doc.expireTime !== undefined) result.expireTime = checkedTime(doc.expireTime);
  return result;
}

function decodePage(page: pb.ListResponse | pb.QueryResponse): Page {
  return { documents: page.documents.map(decodeDocument), nextPageToken: page.nextPageToken };
}

function validateSubscription({ consumer, partition }: Subscription) {
  if (!consumer || Buffer.byteLength(consumer) > 64 ||
      !Number.isInteger(partition) || partition < 0 || partition >= 131072) {
    throw new TypeError("invalid change subscription");
  }
}

export class Namespace {
  readonly #rpc: DocumentService;
  readonly #name: string;

  constructor(rpc: DocumentService, name: string) {
    this.#rpc = rpc;
    this.#name = name;
  }

  async get(key: Key, options: ReadOptions = {}): Promise<Document> {
    const response = await this.#rpc.get({ namespace: this.#name, key, mask: readMask(options) }, options);
    return decodeDocument(response.document);
  }

  /** Results preserve duplicates and order. Reads need not share a snapshot. */
  async batchGet(keys: readonly Key[], options: ReadOptions = {}): Promise<BatchGetResult[]> {
    const request = { namespace: this.#name, keys: [...keys], mask: readMask(options) };
    const { results } = await this.#rpc.batchGet(request, options);
    if (results.length !== keys.length) throw new Error("unexpected BatchGet result count");
    return results.map(({ result }, i) => {
      const document = result.case === "found" ? decodeDocument(result.value) : undefined;
      const key = result.case === "missing" ? keyOf(result.value) : document?.key;
      if (!key || key.collection !== keys[i]?.collection || key.id !== keys[i]?.id) {
        throw new Error("unexpected BatchGet result key");
      }
      return document ? { key, document } : { key };
    });
  }

  async list(collection: string, options: PageOptions = {}): Promise<Page> {
    const { pageSize, pageToken } = options;
    return decodePage(await this.#rpc.list({
      namespace: this.#name, collection, pageSize, pageToken, mask: readMask(options),
    }, options));
  }

  async query(query: Query): Promise<Page> {
    const { collection, index, equalPrefix, nextRange, pageSize, pageToken, allowEventual } = query;
    return decodePage(await this.#rpc.query({
      namespace: this.#name, collection, index, pageSize, pageToken, allowEventual,
      equalPrefix: equalPrefix?.map(encodeScalar),
      nextRange: nextRange && {
        lower: nextRange.lower === undefined ? undefined : encodeScalar(nextRange.lower),
        upper: nextRange.upper === undefined ? undefined : encodeScalar(nextRange.upper),
      },
      mask: readMask(query),
    }, query));
  }

  /** Read the eventually consistent count for a complete index tuple. */
  async count(collection: string, index: string, tuple: readonly Scalar[], options?: CallOptions): Promise<bigint> {
    const response = await this.#rpc.count({
      namespace: this.#name, collection, index, tuple: tuple.map(encodeScalar),
    }, options);
    return response.count;
  }

  /** Send a single atomic batch. Never split or automatically retry a write. */
  async apply(operations: readonly Operation[], options?: CallOptions): Promise<Timestamp | undefined> {
    if (operations.length < 1 || operations.length > 32) throw new TypeError("expected 1 to 32 operations");
    const batch = Array.from(operations, encodeOperation);
    const { updateTime } = await this.#rpc.apply({ namespace: this.#name, batch }, options);
    if (batch.some(op => op.change.case === "put")) return checkedTime(updateTime);
    if (updateTime) throw new Error("unexpected update time for batch without puts");
    return undefined;
  }

  async put(key: Key, body: Body, options: WriteOptions & { expireTime?: Timestamp } = {}): Promise<Timestamp> {
    return (await this.apply([{ type: "put", key, body, condition: options.condition, expireTime: options.expireTime }], options))!;
  }

  /** Selected paths absent from the supplied body are deleted. */
  async patch(key: Key, body: Body, mask: readonly string[], options: WriteOptions = {}): Promise<Timestamp> {
    return (await this.apply([{ type: "patch", key, body, mask, condition: options.condition }], options))!;
  }

  async delete(key: Key, options: WriteOptions = {}): Promise<void> {
    await this.apply([{ type: "delete", key, condition: options.condition }], options);
  }

  /** Yields empty heartbeats as well as changes. Exiting the loop cancels the RPC. */
  async *watchChanges(sub: Subscription, options: CallOptions = {}): AsyncGenerator<Delivery> {
    validateSubscription(sub);
    const { consumer, partition, requireOrigin } = sub;
    const request = { namespace: this.#name, consumer, partition, requireOrigin };
    const stream = this.#rpc.watchChanges(request, { signal: options.signal, timeoutMs: options.timeoutMs ?? 0 });
    for await (const frame of stream) {
      if (frame.offsetExpired) {
        throw new ConnectError(
          `change offset expired: next ${frame.nextOffset}, oldest ${frame.oldestOffset}, end ${frame.endOffset}`,
          Code.OutOfRange,
        );
      }
      validateDelivery(frame);
      yield frame;
    }
  }

  /** Acknowledge a whole nonempty delivery after durable processing. */
  async ackChanges(sub: Subscription, ackToken: Uint8Array, options?: CallOptions): Promise<bigint> {
    validateSubscription(sub);
    if (ackToken.length !== 32) throw new TypeError("expected a 32-byte acknowledgment token");
    const { consumer, partition } = sub;
    const response = await this.#rpc.ackChanges({ namespace: this.#name, consumer, partition, ackToken }, options);
    return response.nextOffset;
  }
}

function validateDelivery({ changes, ackToken, oldestOffset, nextOffset, endOffset }: Delivery) {
  if (nextOffset < oldestOffset || nextOffset + BigInt(changes.length) > endOffset ||
      changes.length > 32 || (changes.length === 0 && nextOffset !== endOffset) ||
      ackToken.length !== (changes.length === 0 ? 0 : 32)) {
    throw new Error("inconsistent change delivery");
  }
  for (const [i, change] of changes.entries()) {
    keyOf(change.key);
    checkedTime(change.updateTime);
    if (change.eventId.length !== 32 || change.offset !== nextOffset + BigInt(i)) {
      throw new Error("inconsistent change event");
    }
  }
}
