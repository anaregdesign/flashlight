# Connecting Flashlight to Hitch

A Document client sends requests to Flashlight. Flashlight owns document rules, indexes and projections. The Hitch Go SDK turns each guarded write into an atomic operation on one Keyspace. Only Hitch Stores persist data, decisions and Group progress. See [Flashlight #110](https://github.com/anaregdesign/flashlight/issues/110) and [Hitch #160](https://github.com/anaregdesign/hitch/issues/160) for scope.

```mermaid
flowchart LR
  A[Document client] -->|ConnectRPC| F[Flashlight]
  W[Initializer / projector / rebuild] --> S
  F --> S[Hitch SDK]
  S -->|direct| D[Direct backend]
  S -->|gateway| G[Gateway backend]
  G -->|mTLS| GW[Hitch Gateway]
  GW --> GD[Direct backend]
  GD -->|mTLS| H[Hitch Stores]
  D -->|mTLS| H
  H --> T[Tarp on each Store]
```

Choose the route in process configuration. The Document API and the namespace contents are identical. The service, initializer, projection workers, rebuild and subscription manager all use the same settings. The health probe contacts only Flashlight.

| Setting | Direct | Gateway |
| --- | --- | --- |
| `FLASHLIGHT_HITCH_MODE` | `direct` | `gateway` |
| Destination | `FLASHLIGHT_HITCH_SEEDS` lists three Catalog voters | `FLASHLIGHT_HITCH_ENDPOINT` specifies one HTTPS origin |
| Network | Reach every advertised Store | Reach only Gateway or its mTLS pass-through load balancer |
| Data certificate | `hitch://coordinator/server` | `hitch://client/server` |
| Subscription manager certificate | `hitch://operator/ops` | `hitch://operator/ops` with a Gateway operator binding |
| Trade-off | Lowest hop count, client routes shards | Additional hop, Store access and routing stay behind Gateway |

The settings are mutually exclusive. A missing mode, an invalid origin or both destinations together are configuration errors. When Gateway cannot be reached, the SDK never dials a Store. See the [connection variables](configuration.md#hitch-connection) and [Docker setup](service-client-release.md#start-the-server-with-an-expiry-index).

## Authorize the route

For one namespace named `library`, use matching [Hitch settings](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/configuration.md) on all Stores. The following example gives separate identities to Flashlight, its worker and its manager. Provision messaging separately for the desired [Topics and Groups](managed.md). Omit the worker and operator grants if they are unused.

```dotenv
HITCH_STORE_KEYSPACE_GRANTS=coordinator/server=flashlight.library,coordinator/projector=flashlight.library,operator/ops=flashlight.library
```

In Direct mode the data processes hold their own coordinator keys. In Gateway mode they carry client keys. Each Gateway authenticates the caller's certificate and selects a corresponding Store-facing identity by role and ID. For this example, configure the following JSON as `HITCH_GATEWAY_PRINCIPALS` on each replica.

```json
[
  {"role":"client","id":"server","keyspaces":["flashlight.library"],"cert_file":"/server/cert.pem","key_file":"/server/key.pem"},
  {"role":"client","id":"projector","keyspaces":["flashlight.library"],"cert_file":"/projector/cert.pem","key_file":"/projector/key.pem"},
  {"role":"operator","id":"ops","keyspaces":["flashlight.library"],"cert_file":"/ops/cert.pem","key_file":"/ops/key.pem"}
]
```

The two data bindings load coordinator certificates for `server` and `projector`. The operator binding loads a separate operator certificate for `ops`. Set `HITCH_GATEWAY_SIGNING_KEY_FILE` to a protected file holding exactly 32 random bytes. Keep the same key on every replica and after restart. Configure `HITCH_GATEWAY_ID` to match the Gateway leaf URI `hitch://gateway/<id>`, set `HITCH_STORE_SEEDS` to the three Catalog origins and include the client and Store issuers in `HITCH_TLS_CA_FILE`. Keep Store credentials inside the storage network. Restrict the manager to its operator binding and use dedicated credentials for administration. Use a private network and a CA with controlled issuance. With a shared CA, anyone holding an operator certificate and network access to a Store could contact its privileged RPCs.

The names in the Store's publishing and Group policies are coordinator IDs. Use the same IDs for Gateway client certificates and the same `FLASHLIGHT_PROJECTION_PRINCIPAL` on the manager and workers. Flashlight separately authenticates Document clients. They share access to **all** namespaces registered on that endpoint. Use separate deployments and Hitch grants for separate trust domains.

## What a write and a watch do

```mermaid
sequenceDiagram
  participant App
  participant F as Flashlight
  participant H as Hitch SDK
  participant G as Gateway
  participant S as Stores
  App->>F: Apply document batch
  F->>H: Conditional Apply with indexes and publications
  alt Direct
    H->>S: Coordinate transaction
    S-->>H: Durable decision
  else Gateway
    H->>G: Apply over mTLS
    G->>S: Coordinate as the mapped principal
    S-->>G: Durable decision
    G-->>H: Return decision
  end
  H-->>F: Result or unknown outcome
  F-->>App: Result or unknown outcome
  App->>F: WatchChanges
  F->>H: Subscribe with Group, partition and credits
  alt Direct
    H->>S: Subscribe
    S-->>H: Whole range and ACK token
  else Gateway
    H->>G: Subscribe
    G->>S: Subscribe as mapped principal
    S-->>G: Whole range and ACK token
    G-->>H: Forward with backpressure
  end
  H-->>F: Delivery
  F-->>App: Change events
  App->>F: AckChanges after durable processing
  F->>H: Ack the same token
  alt Direct
    H->>S: Confirm delivery
  else Gateway
    H->>G: Confirm delivery
    G->>S: Forward token as mapped principal
  end
  S->>S: Advance the durable Group cursor
```

Each write commits its publication obligations in the same decision as the document and index updates. A lost write reply can mean the transaction committed. Flashlight preserves the unknown outcome and never automatically resubmits such a write. Reconcile the document state and any external effects before taking action. A reconnected subscription can land on another Gateway. The Store retains unacknowledged progress and may deliver a range again. Make effects idempotent by event ID. A projection worker confirms only completed work and stops on an uncertain transaction. See [change delivery](changes.md) and [projection recovery](projection-engine.md).

## Verify a deployment

Run `scripts/check-hitch.sh` for both routes, or pass `direct` or `gateway` for one run. Each run uses a fresh three-Store cluster. In Gateway mode a dedicated internal Docker network contains only the three Stores and Gateway, and Flashlight containers receive no seed list. The same integration tests exercise namespace isolation, conditional writes, queries, change streams, projection rebuild, managed reassignment, replay expiry, denials outside data and operator grants, Store outage and reopen. After recovery the tests consume pending changes through the restarted replica, acknowledge on its peer and repeatedly cancel and reopen the watch beyond the stream admission limit. The Gateway run also stops and restarts Gateway while Flashlight stays up. If Docker has exhausted its address pools, choose two unused private subnets for `HITCH_FIXTURE_SUBNET` and `HITCH_FIXTURE_STORE_SUBNET`. Keep the source cluster and its volumes intact during deployment. For a new installation initialize empty, dedicated Keyspaces once and validate readiness, point reads, indexed writes and Group progress before directing traffic.
