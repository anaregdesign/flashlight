# Flashlight with Hitch

Install a private Document API and a dedicated three-voter Hitch cluster in one Helm release. The Server connects directly to all three Stores over mTLS. Only Stores have persistent volumes. Chart `0.2.1` pins Flashlight Server `v0.11.0` and Hitch Store `v0.16.0` by multi-platform digest. This configuration supports synchronous indexes. It does not provision change feeds, projection workers, backup automation or a public endpoint.

## Try it locally

From a Flashlight checkout, run `deploy/helm/kind-smoke.sh` with Docker, kind, Helm, kubectl, jq, Bash, curl and OpenSSL 1.1.1 or newer. It creates its own cluster and temporary kubeconfig, installs the packaged chart, writes the same key in two databases, scales to two Servers, checks both documents and their update times, then reinstalls on retained PVCs without initialization and checks the data again before deleting the cluster. The test certificates expire after 24 hours.

## Prepare a namespace

Use Kubernetes 1.31 or later with three schedulable hosts with durable storage. Required Pod anti-affinity separates voters by hostname. Plan independent failure domains, backups and [Store capacity](https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/operations.md#store-capacity-preflight) before storing valuable data. The defaults request 500m CPU, 1 GiB memory and a 20 GiB ReadWriteOnce volume per Store, plus 250m CPU and 512 MiB memory per Server. Each database needs a temporary initialization Job on a fresh install. Allow resources for these Jobs to run concurrently. These are starting values for evaluation.

Use a new namespace, a release name starting with a letter and a fresh random 16-byte Hitch incarnation. Save the incarnation securely for the lifetime of these volumes. Create it **once**.

```sh
kubectl config current-context
kubectl create namespace books
kubectl -n books create secret generic library-cluster \
  --from-literal=incarnation="$(openssl rand -hex 16)"
```

Provision six existing Secrets in `books`. Each contains `cert.pem`, `key.pem` and `ca.pem`. The mounted CA bundle verifies the peer. Keep private keys out of Helm values and release history. Use a dedicated Hitch CA and separate Flashlight trust, with tightly controlled issuance. The names below assume release `library` and `clusterDomain: cluster.local`.

| Secret | Leaf certificate requirements |
| --- | --- |
| `library-store-1-tls` through `library-store-3-tls` | Server and client auth. For each N from 1 to 3 use URI `hitch://store/N` and DNS `library-store-N-0.library-peer.books.svc.cluster.local`. |
| `library-coordinator-tls` | Client auth, URI such as `hitch://coordinator/library`. Trust the Store servers. |
| `library-server-tls` | Server auth, DNS `library.books.svc.cluster.local` and IP `127.0.0.1` for the probe. Trust the authorized client issuers. |
| `library-probe-tls` | Client auth with the exact probe URI below. Trust the Flashlight server. |

Issue a separate client certificate to the application with a Document URI. Never distribute the coordinator or probe key to clients. Restrict Secret access and network reachability. See the [mTLS guide](https://github.com/anaregdesign/flashlight/blob/server/v0.11.0/docs/mutual-tls.md) for rotation.

For a **disposable test only**, the following commands create matching Secrets in the fresh namespace above. Use the chart's default test identities instead of the production example in the next section. The application credentials stay in `$work/pki/document`.

```bash
work=$(mktemp -d)
deploy/helm/test-pki.sh library books "$work/pki"
for role in store-1 store-2 store-3 coordinator server probe; do
  kubectl -n books create secret generic "library-$role-tls" --from-file="$work/pki/$role"
done
```

## Install

List each database by name under `databases`. Each name selects one dedicated Hitch Keyspace. Configure synchronous indexes per database before the first install. The Server receives the full list as `FLASHLIGHT_DATABASES`. Each initialization Job receives just its own `FLASHLIGHT_DATABASE` and `FLASHLIGHT_INDEXES`.

**All authorized Document clients can read and write every database.** Use this shared endpoint for applications that trust each other. Each RPC selects one database, including batch operations. Transactions cannot span databases.

Set the exact URI SANs in the values file. This example `library.yaml` uses your own PKI. For the disposable test use `{}` in `library.yaml`.

```yaml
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
  --version 0.2.1 -n books -f library.yaml --wait --wait-for-jobs --timeout 12m
```

Connect to `https://library.books.svc.cluster.local:8080` from inside the cluster. With these values, `client.Database("east")` and `client.Database("west")` can both use collection `books` and ID `001` independently. Only `east` has the `by_author` index. The default values register a single database named `flashlight`. Set `databases`, `clusterDomain`, `store.storageClass`, `store.size` and resource requests in your values file as needed. See [values.yaml](https://github.com/anaregdesign/flashlight/blob/main/deploy/helm/flashlight-hitch/values.yaml) for all defaults.

## Operate and recover

- Each install Job waits for all three TCP listeners, then runs `flashlight-init` with a zero retry budget. Only a terminated wait container (exit 137 or 143) qualifies for automatic replacement. The Server can restart until every manifest is available. The Service admits traffic only after `flashlight-probe` succeeds over mTLS. TCP readiness on a Store alone does not prove quorum.
- Jobs follow the zero-based order in `databases`. On failure inspect `kubectl -n books logs job/library-init-0 -c initialize` for east or `job/library-init-1` for west, the Store logs and events. A missing response can mean the manifest was committed. Verify the outcome and intended catalog before taking further action. Never blindly repeat initialization or clear the volumes.
- `helm upgrade` skips initialization. Before adding a database on upgrade, run `flashlight-init` separately on its empty Keyspace with the intended index definitions. Register it on all replicas, then direct client traffic to it. Removing a database from the list preserves its data.
- To scale, keep the same chart, images and values file and set `--set server.replicas=2`. Indexes are fixed at initialization. To reattach the same initialized databases after uninstall, preserve the namespace, release name, cluster incarnation, DNS, Keyspace names, certificates and all three PVCs. Install with `--set initialize=false`. Avoid rollback to an install revision containing initialization Jobs, including automatic rollback on the first upgrade. It can recreate the Jobs. Use an explicit upgrade to a known compatible configuration with `initialize=false` instead.
- Store StatefulSets use `OnDelete`. Apply compatible configuration changes one voter at a time, checking replication and quorum before proceeding. The disruption budget covers voluntary evictions. PVC templates cannot resize existing claims.
- Flashlight v0 releases can break compatibility even in patches. For incompatible releases, keep the source and follow the [transfer and recovery guide](https://github.com/anaregdesign/flashlight/blob/server/v0.11.0/docs/operations.md) with fresh volumes.

## Clean up

`helm uninstall library -n books --wait` retains the Store PVCs and pre-existing Secrets. Storage can continue to incur charges. Keep them for any data you need.

Only for an isolated, disposable test, delete the test namespace after uninstall with `kubectl delete namespace books`. Remove the temporary test credentials from your machine. Verify the corresponding PVs and cloud disks were removed. With a Retain reclaim policy, release the underlying storage separately after confirming its identity.
