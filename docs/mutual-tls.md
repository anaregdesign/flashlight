# Mutual TLS

Every inbound listener requires TLS 1.3 or later with mutual authentication. Use separate certificates and trust settings for inbound connections and outbound Hitch connections.

Each inbound client leaf must contain exactly one URI SAN. Use an absolute URI with a host, without credentials, wildcards, query or fragment. A missing, repeated or second URI SAN invalidates the identity even if one value matches a grant. Flashlight compares the verified URI with the configured allowlist for the requested route. See the [authentication contract](authentication.md).

| Connection | Server verification | Client identity |
| --- | --- | --- |
| Application, scraper or probe to Flashlight | Client verifies the Flashlight certificate against its CA bundle and the endpoint DNS or IP SAN. | Flashlight verifies the client chain and matches an exact URI SAN on the leaf. The Server grants Document, metrics, and probe access separately. All three roles can use health routes. Background listeners only serve the metrics role. |
| Flashlight to Stores (Direct) | The Hitch SDK verifies Store certificates against `FLASHLIGHT_HITCH_CA_FILE` and the advertised HTTPS origins. | Use a coordinator certificate with URI `hitch://coordinator/<name>` and explicit Store Keyspace grants. |
| Flashlight to Gateway | The Hitch SDK verifies the configured HTTPS endpoint and Gateway role. | Use `hitch://client/<name>`. Each Gateway maps the verified identity to its matching Store coordinator. [Grant configuration](hitch.md#authorize-the-route) |
| Subscription manager to Hitch | Verify the selected endpoint as above. | Use a separate `hitch://operator/<name>` certificate and authorize only the manager. |

Put each certificate leaf first in its PEM chain, followed by any required intermediates in issuer order. Use private ingress and least-privilege certificate issuance. See [settings](configuration.md#listener-and-tls) and the [Hitch TLS identities](https://github.com/anaregdesign/hitch/blob/v0.19.0/docs/configuration.md#store).

`WatchChanges` and `AckChanges` also require an explicit [change Group binding](configuration.md#listener-and-tls). A client-supplied header or consumer name cannot grant access. Authorize the outbound principal for the required Topic and Group roles on each Store. Give each process the credential for its route and keep coordinator keys inside the Store network in Gateway mode. The reserved `flashlight-projections` Group is unavailable to Document clients. See [feed provisioning](changes.md#provision-the-feed).

## Local development

For an automated disposable setup with both mTLS connections, run `scripts/check-hitch.sh` from the repository root. To use a development Hitch cluster you already provisioned, export its [connection variables](configuration.md#hitch-connection) from the host and reserve a fresh Keyspace. The following creates only the inbound Flashlight certificates. Do not reuse the development CA or credentials outside this environment.

```bash
umask 077
dev=$(mktemp -d "${TMPDIR:-/tmp}/flashlight-mtls.XXXXXX")
mkdir -p "$dev/pki" "$dev/bin"
openssl req -new -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -days 30 -subj /CN=FlashlightDevelopmentCA -config /dev/null \
  -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
  -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$dev/pki/ca.key" -out "$dev/pki/ca.pem"

issue_leaf() {
  local target="$1" name="$2" usage="$3" san="$4"
  mkdir -p "$target"
  printf 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=%s\nsubjectAltName=%s\n' \
    "$usage" "$san" > "$dev/pki/$name.ext"
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -config /dev/null -subj "/CN=$name" -keyout "$target/tls.key" -out "$dev/pki/$name.csr" &&
  openssl x509 -req -days 7 -in "$dev/pki/$name.csr" \
    -CA "$dev/pki/ca.pem" -CAkey "$dev/pki/ca.key" \
    -set_serial "0x$(openssl rand -hex 16)" -extfile "$dev/pki/$name.ext" \
    -out "$target/tls.crt"
}

issue_leaf "$dev/server/initial" server serverAuth 'DNS:localhost,IP:127.0.0.1'
issue_leaf "$dev/orders" orders clientAuth 'URI:spiffe://dev.flashlight.local/orders'
issue_leaf "$dev/probe" probe clientAuth 'URI:spiffe://dev.flashlight.local/probe'
cp "$dev/pki/ca.pem" "$dev/server/initial/client-ca.pem"
cp "$dev/pki/ca.pem" "$dev/probe/server-ca.pem"
ln -s initial "$dev/server/current"
```

With the [Hitch connection](configuration.md#hitch-connection) settings already exported, build, initialize the reserved Keyspace once, then serve on loopback. This example reserves `blog`.

```sh
go build -o "$dev/bin/" ./server/cmd/...
FLASHLIGHT_HITCH_KEYSPACE=blog "$dev/bin/flashlight-init"
FLASHLIGHT_DATABASES='["blog"]' \
FLASHLIGHT_TLS_CERT_FILE="$dev/server/current/tls.crt" \
FLASHLIGHT_TLS_KEY_FILE="$dev/server/current/tls.key" \
FLASHLIGHT_TLS_CLIENT_CA_FILE="$dev/server/current/client-ca.pem" \
FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS='["spiffe://dev.flashlight.local/orders"]' \
FLASHLIGHT_TLS_PROBE_CLIENT_URIS='["spiffe://dev.flashlight.local/probe"]' \
  "$dev/bin/flashlight"
```

In another terminal set `dev` to the same directory. Check readiness with a fresh mTLS connection:

```sh
FLASHLIGHT_PROBE_URL=https://127.0.0.1:8080/readyz \
FLASHLIGHT_PROBE_CA_FILE="$dev/probe/server-ca.pem" \
FLASHLIGHT_PROBE_CERT_FILE="$dev/probe/tls.crt" \
FLASHLIGHT_PROBE_KEY_FILE="$dev/probe/tls.key" \
  "$dev/bin/flashlight-probe"
```

To exercise rotation, issue another server key and cert with the same SANs and CA. Publish the entire generation together in the terminal where `issue_leaf` is defined:

```sh
issue_leaf "$dev/server/rotated" server serverAuth 'DNS:localhost,IP:127.0.0.1'
cp "$dev/pki/ca.pem" "$dev/server/rotated/client-ca.pem"
ln -s rotated "$dev/server/next"
python3 -c 'import os, sys; os.replace(sys.argv[1], sys.argv[2])' \
  "$dev/server/next" "$dev/server/current"
```

Repeat the probe on a new connection and verify the served serial against `openssl x509 -in "$dev/server/rotated/tls.crt" -noout -serial`. Store the private CA key outside repository and container mounts.

## Containers and Kubernetes

Mount inbound server, client trust, probe, and outbound Hitch material separately, as stable read-only directories. Do not mount individual files or Kubernetes `subPath` entries if you expect replacement files to surface. Keep workload credentials outside image layers and readable by container UID/GID `65532:65532`. See the [Docker service example](service-client-release.md#start-the-server-with-an-expiry-index).

For Kubernetes, use short-lived certificates from a restricted issuer, such as cert-manager with `privateKey.rotationPolicy: Always`. Create the inbound server certificate for the Service DNS name and the IP or name used by the local probe. Issue client certificates with `client auth` and the approved URI SAN. Restrict Secret access, enable encryption at rest, and allow connections only from intended callers and to the advertised Hitch origins. End-to-end mTLS preserves the caller identity; a terminating proxy that opens a new connection supplies its own identity.

Run `flashlight-init` as a one-time Job per database with `FLASHLIGHT_HITCH_KEYSPACE`, the Hitch settings and optional `FLASHLIGHT_INDEXES` and `FLASHLIGHT_CHANGES`. Start the Deployment after it succeeds; do not make initialization an init container that runs on every restart. For asynchronous indexes, run [separate workers](changes.md#initialize-and-run) with outbound Hitch credentials. The Deployment needs no PVC. Set `FLASHLIGHT_DATABASES` on the Deployment and select one `FLASHLIGHT_HITCH_KEYSPACE` per worker. Keep credentials on separate mounts. All Document identities can access all registered databases. With the four [probe variables](configuration.md#https-readiness-probe) set in the container, configure:

```yaml
startupProbe:
  tcpSocket: {port: https}
  periodSeconds: 5
  failureThreshold: 60
readinessProbe:
  exec:
    command: ["/usr/local/bin/flashlight-probe"]
  periodSeconds: 5
  timeoutSeconds: 5
```

Set the startup budget from observed store-open latency and the Pod termination grace period longer than `FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT`. The startup probe checks only the listener; authenticated readiness is the traffic gate. `flashlight-probe` verifies the Flashlight server and requires that it request the probe's client certificate, that the probe present it in that handshake, and that `/readyz` return HTTP 204. A successful probe checks that connection only. Flashlight enforces client authentication separately for every new connection. The built-in Kubernetes HTTPS probe has no client certificate setting and skips server certificate verification. Do not use the Hitch-dependent readiness check as a liveness restart trigger. See [Kubernetes probe configuration](https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/).

## Rotate credentials

1. Publish matching inbound server certificate and key together. Flashlight checks the inbound PEM files every five seconds, rejects invalid material without discarding the active configuration, and applies a valid update to new handshakes. Existing connections retain their original authentication; TLS session resumption is disabled.
2. Update and reconnect inbound clients with renewed keys and certificates. For a CA change, publish both CAs to the verifiers first, confirm they loaded, then switch leaf issuers. Retire the old CA only after verified connections use the new chain. Restart Flashlight for URI allowlist changes.
3. Rotate outbound Hitch credentials separately. Roll the Flashlight processes to load new client credentials or server trust. Inbound reload leaves the existing Hitch SDK client unchanged. In Gateway mode rotate the separate Store-facing identities on Gateway replicas and preserve the shared signing key. Verify authenticated readiness plus representative Document calls before proceeding to the next process.

Monitor the served certificate and issuance/delivery failures. The inbound listener logs `TLS credentials reloaded` or `TLS credential reload rejected`. If a client private key is compromised, reissuing the same URI from the same trusted CA does not revoke the previous leaf. Remove the URI or affected trust as appropriate and disconnect existing sessions. For the Hitch credential, use the Store and Gateway PKI and network controls as well.

## Go SDK

Give the application its Document certificate chain, key, and Flashlight server CA bundle. Use a request deadline for unary operations. For a long-lived [change stream](changes.md#consume-changes) pass a cancellable context and leave the HTTP client's overall timeout unset. Allow additional HTTP/1.1 connections for unary ACKs when limiting `MaxConnsPerHost`. A watch holds its connection until the stream ends.

```go
package example

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func newFlashlightClient(baseURL, serverCAFile, clientCertFile, clientKeyFile string) (*sdk.Client, error) {
	caPEM, err := os.ReadFile(serverCAFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("invalid Flashlight server CA bundle")
	}
	certificate, err := tls.LoadX509KeyPair(clientCertFile, clientKeyFile)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		Certificates: []tls.Certificate{certificate},
	}
	return sdk.NewClient(&http.Client{Transport: transport}, baseURL), nil
}
```

This example loads static credentials. On rotation, stop the existing watches, recreate the client, and close the old transport's idle connections. Reopen streams with the new credentials and resume from durable Group progress. See the [service client examples](service-client-release.md#write-and-patch-with-json).

## Prometheus

For both the Server and [background listeners](configuration.md#background-metrics), use a distinct certificate whose sole URI SAN matches the metrics allowlist. Give Prometheus access to the Flashlight CA bundle and to only its own client key. Restart or reload the scraper as required by its configuration when trust changes.

```yaml
scrape_configs:
  - job_name: flashlight
    scheme: https
    tls_config:
      ca_file: /etc/prometheus/flashlight/server-ca.pem
      cert_file: /etc/prometheus/flashlight/client.pem
      key_file: /etc/prometheus/flashlight/client-key.pem
    static_configs:
      - targets: ["flashlight.data.svc.cluster.local:8080"]
```
