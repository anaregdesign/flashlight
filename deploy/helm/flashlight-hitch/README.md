# Flashlight with Hitch

Install a private Document API and a dedicated three-voter Hitch cluster in one Helm release. Set `hitch.mode` to `direct` for mTLS to Stores, or `gateway` to run stateless Gateways behind an internal Service. Only Stores have persistent volumes. Chart `0.4.0` pins [Flashlight Server `v0.13.1`](https://github.com/anaregdesign/flashlight/releases/tag/server/v0.13.1) and [Hitch `v0.18.0`](https://github.com/anaregdesign/hitch/releases/tag/v0.18.0) Store and Gateway images by multi-platform digest. This configuration supports synchronous indexes. It does not provision change feeds, projection workers, backup automation or a public endpoint.

## Try it locally

From a Flashlight checkout, run `deploy/helm/kind-smoke.sh` with Docker, kind, Helm, kubectl, jq, Bash, curl and OpenSSL 1.1.1 or newer. It creates its own cluster and temporary kubeconfig, installs the packaged chart, writes the same key in two databases, switches from Direct to Gateway and scales to two Servers. It writes through Gateway, replaces both Gateway Pods and verifies the three documents and their update times. It then reinstalls on retained PVCs without initialization, verifies the same revisions through Direct and deletes the cluster. The test certificates expire after 24 hours.

## Prepare a namespace

Use Kubernetes 1.31 or later with three schedulable hosts with durable storage. Required Pod anti-affinity separates voters by hostname. Plan independent failure domains, backups and [Store capacity](https://github.com/anaregdesign/hitch/blob/v0.18.0/docs/operations.md#store-capacity-preflight) before storing valuable data. The defaults request 500m CPU, 1 GiB memory and a 20 GiB ReadWriteOnce volume per Store, plus 250m CPU and 512 MiB memory per Server and 100m CPU and 256 MiB memory per Gateway. Each database needs a temporary initialization Job on a fresh install. Allow resources for these Jobs to run concurrently. These are starting values for evaluation.

Use a new namespace, a release name starting with a letter and a fresh random 16-byte Hitch incarnation. Save the incarnation securely for the lifetime of these volumes. Create it **once**.

```sh
kubectl config current-context
kubectl create namespace books
kubectl -n books create secret generic library-cluster \
  --from-literal=incarnation="$(openssl rand -hex 16)"
```

Provision six existing TLS Secrets in `books` for Direct, or eight for Gateway. Each contains `cert.pem`, `key.pem` and `ca.pem`. The mounted CA bundle verifies the peer. Keep private keys out of Helm values and release history. Use a dedicated Hitch CA and separate Flashlight trust, with tightly controlled issuance. The names below assume release `library` and `clusterDomain: cluster.local`.

| Secret | Leaf certificate requirements |
| --- | --- |
| `library-store-1-tls` through `library-store-3-tls` | Server and client auth. For each N from 1 to 3 use URI `hitch://store/N` and DNS `library-store-N-0.library-peer.books.svc.cluster.local`. |
| `library-coordinator-tls` | Client auth, URI `hitch://coordinator/flashlight` by default. Trust the Store servers. Gateway mode mounts this only into Gateway Pods. |
| `library-gateway-tls` (Gateway mode) | Server auth, DNS `library-gateway.books.svc.cluster.local`, URI `hitch://gateway/library`. The bundle must verify Gateway clients and Stores. |
| `library-client-tls` (Gateway mode) | Client auth, URI `hitch://client/flashlight` by default. Trust the Gateway servers. |
| `library-server-tls` | Server auth, DNS `library.books.svc.cluster.local` and IP `127.0.0.1` for the probe. Trust the authorized client issuers. |
| `library-probe-tls` | Client auth with the exact probe URI below. Trust the Flashlight server. |

For Gateway mode also provision a separate `library-gateway-signing` Secret containing the key `signing-key` with exactly 32 random bytes. Keep it stable across all replicas, restarts and TLS rotations. Losing or replacing it invalidates outstanding signed handles.

Issue a separate client certificate to the application with a Document URI. Never distribute the coordinator or probe key to clients. Restrict Secret access and network reachability. See the [mTLS guide](https://github.com/anaregdesign/flashlight/blob/server/v0.13.1/docs/mutual-tls.md) for rotation.

For a **disposable test only**, the following commands create matching Secrets in the fresh namespace above. Use the chart's default test identities instead of the production example in the next section. The application credentials stay in `$work/pki/document`.

```bash
work=$(mktemp -d)
deploy/helm/test-pki.sh library books "$work/pki"
kubectl -n books create secret generic library-gateway-signing --from-file="$work/pki/signing-key"
for role in store-1 store-2 store-3 coordinator client gateway server probe; do
  kubectl -n books create secret generic "library-$role-tls" --from-file="$work/pki/$role"
done
```

## Install

List each database by name under `databases`. Each name selects one dedicated Hitch Keyspace. Configure synchronous indexes per database before the first install. The Server receives the full list as `FLASHLIGHT_DATABASES`. Each initialization Job receives just its own `FLASHLIGHT_DATABASE` and `FLASHLIGHT_INDEXES`.

**All authorized Document clients can read and write every database.** Use this shared endpoint for applications that trust each other. Each RPC selects one database, including batch operations. Transactions cannot span databases.

The chart derives each Store's Keyspace grants from `hitch.principal` and the database list. Match this ID to the coordinator and Gateway client SANs. The Gateway Service uses port 8443, two replicas by default and no session affinity. Only the Gateway mounts Store-facing credentials in this mode. The initializer and Server share a dedicated Gateway client identity. A NetworkPolicy allows these Pods outbound DNS on TCP and UDP port 53 and the Gateway Pods on TCP port 8443. Use a CNI that enforces egress policy and check for other additive grants. Keep all other workloads outside the Store network unless they require access. No operator credentials or subscription administration are provisioned.

Set the exact URI SANs in the values file. This example `library.yaml` uses your own PKI. For the disposable test use `{}` in `library.yaml`.

```yaml
hitch:
  mode: gateway
  principal: flashlight
gateway:
  replicas: 2
server:
  documentClientURIs: [spiffe://example.org/books/app]
  probeClientURI: spiffe://example.org/books/health
databases:
  - name: east
    indexes:
      - collection: books
        name: by_author
        fields:
          - path: [author]
            type: string
  - name: west
    indexes: []
```

Install from a checkout with Helm 4. The following commands use the same release name and namespace as the certificate examples.

```sh
helm install library deploy/helm/flashlight-hitch -n books -f library.yaml \
  --wait --wait-for-jobs --timeout 12m
kubectl -n books get pods,pvc
```

For a published version, use the OCI package in place of the source directory.

```sh
helm install library oci://ghcr.io/anaregdesign/charts/flashlight-hitch \
  --version 0.4.0 -n books -f library.yaml --wait --wait-for-jobs --timeout 12m
```

Connect to `https://library.books.svc.cluster.local:8080` from inside the cluster. With these values, `client.Database("east")` and `client.Database("west")` can both use collection `books` and ID `001` independently. Only `east` has the `by_author` index. The default values register a single database named `flashlight`. Set `databases`, `clusterDomain`, `store.storageClass`, `store.size` and resource requests in your values file as needed. See [values.yaml](https://github.com/anaregdesign/flashlight/blob/main/deploy/helm/flashlight-hitch/values.yaml) for all defaults.

## Operate and recover

- Each install Job waits for the three Store listeners (Direct) or the Gateway Service (Gateway), then runs `flashlight-init` with a zero retry budget. Only a terminated wait container (exit 137 or 143) qualifies for automatic replacement. The Server can restart until every manifest is available. The Service admits traffic only after `flashlight-probe` succeeds over mTLS. TCP readiness on a Store alone does not prove quorum.
- Jobs follow the zero-based order in `databases`. On failure inspect `kubectl -n books logs job/library-init-0 -c initialize` for east or `job/library-init-1` for west, the Store logs and events. A missing response can mean the manifest was committed. Verify the outcome and intended catalog before taking further action. Never blindly repeat initialization or clear the volumes.
- `helm upgrade` skips initialization. Before adding a database, provision its Keyspace grants on every Store and Gateway, safely restart each affected process and run `flashlight-init` separately on its empty Keyspace with the intended index definitions. Keep client traffic drained during this operation. Register it on all replicas and confirm readiness before resuming traffic. Removing a database from the list preserves its data.
- To scale, keep the same chart, images and values file and set `--set server.replicas=2`. Indexes are fixed at initialization. To reattach the same initialized databases after uninstall, preserve the namespace, release name, cluster incarnation, DNS, Keyspace names, certificates and all three PVCs. Install with `--set initialize=false`. Avoid rollback to an install revision containing initialization Jobs, including automatic rollback on the first upgrade. It can recreate the Jobs. Use an explicit upgrade to a known compatible configuration with `initialize=false` instead.
- Store StatefulSets use `OnDelete`. Apply compatible configuration changes one voter at a time, checking replication and quorum before proceeding. The disruption budget covers voluntary evictions. PVC templates cannot resize existing claims.
- Flashlight v0 releases can break compatibility even in patches. For incompatible releases, keep the source and follow the [transfer and recovery guide](https://github.com/anaregdesign/flashlight/blob/server/v0.13.1/docs/operations.md) with fresh volumes.

## Clean up

`helm uninstall library -n books --wait` retains the Store PVCs and pre-existing Secrets. Storage can continue to incur charges. Keep them for any data you need.

Only for an isolated, disposable test, delete the test namespace after uninstall with `kubectl delete namespace books`. Remove the temporary test credentials from your machine. Verify the corresponding PVs and cloud disks were removed. With a Retain reclaim policy, release the underlying storage separately after confirming its identity.
