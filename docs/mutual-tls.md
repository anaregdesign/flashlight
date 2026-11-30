# Mutual TLS

Flashlight verifies client certificates against a deployment CA bundle and authorizes requests by exact URI Subject Alternative Name (SAN) on the verified leaf certificate. Clients verify the server certificate against their own CA bundle and the DNS name or IP address in the endpoint. Put the leaf first in each certificate chain file, followed by the required intermediates in issuer order.

Keep the Document, metrics, probe, Admin reader, and Admin operator URI allowlists disjoint. Issue a separate key and a certificate with one role URI to each workload instance. The issuing PKI must restrict who can obtain each URI. The probe role can call `/readyz` and `/livez`. Document and metrics identities can also call these endpoints.

Operate issuance and rotation through your PKI and deployment system. The Admin API provides storage maintenance. Flashlight reads its configured TLS files at startup and checks them every five seconds while serving. A valid update takes effect for new TLS handshakes without reopening the database. A failed reload keeps the previously loaded credentials and trust bundle. URI allowlists come from the process environment and change on restart. [Configuration reference](configuration.md#listener-and-tls)

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** Use these instructions with a release that includes TLS reload and the probe command.

## Local development

Create a short-lived CA for one development environment. Store its key outside the repository and trust it only in development clients. The following example uses OpenSSL to issue a server key and separate Document and probe client keys. Run it from the repository root. [OpenSSL certificate extensions](https://docs.openssl.org/3.5/man5/x509v3_config/)

```sh
umask 077
export FLASHLIGHT_DEV_DIR="$(mktemp -d "${TMPDIR:-/tmp}/flashlight-mtls.XXXXXX")"
dev="$FLASHLIGHT_DEV_DIR"
mkdir -p "$dev/pki" "$dev/server/v1" "$dev/orders" "$dev/probe" "$dev/bin"
cat > "$dev/pki/ca.ext" <<'CONFIG'
[req]
distinguished_name = dn
x509_extensions = ca
[dn]
[ca]
basicConstraints = critical,CA:TRUE,pathlen:0
keyUsage = critical,keyCertSign,cRLSign
subjectKeyIdentifier = hash
CONFIG
openssl req -new -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -days 30 -subj /CN=FlashlightDevelopmentCA -config "$dev/pki/ca.ext" \
  -keyout "$dev/pki/ca.key" -out "$dev/pki/ca.pem"

issue_leaf() {
  local target="$1" name="$2" usage="$3" san="$4"
  mkdir -p "$target"
  printf 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=%s\nsubjectAltName=%s\n' \
    "$usage" "$san" > "$dev/pki/$name.ext"
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -subj "/CN=$name" -keyout "$target/tls.key" -out "$dev/pki/$name.csr" &&
  openssl x509 -req -days 7 -in "$dev/pki/$name.csr" \
    -CA "$dev/pki/ca.pem" -CAkey "$dev/pki/ca.key" \
    -set_serial "0x$(openssl rand -hex 16)" -extfile "$dev/pki/$name.ext" \
    -out "$target/tls.crt"
}

issue_leaf "$dev/server/v1" server serverAuth 'DNS:localhost,DNS:flashlight,IP:127.0.0.1'
issue_leaf "$dev/orders" orders clientAuth 'URI:spiffe://dev.flashlight.local/orders'
issue_leaf "$dev/probe" probe clientAuth 'URI:spiffe://dev.flashlight.local/probe'
cp "$dev/pki/ca.pem" "$dev/server/v1/client-ca.pem"
cp "$dev/pki/ca.pem" "$dev/probe/server-ca.pem"
ln -s v1 "$dev/server/current"
```

Build the binaries, initialize a database once, then start the Server with its loopback listener.

```sh
go build -o "$dev/bin/" ./server/cmd/...
export FLASHLIGHT_DATA_DIR="$dev/db"
"$dev/bin/flashlight-init"
FLASHLIGHT_TLS_CERT_FILE="$dev/server/current/tls.crt" \
FLASHLIGHT_TLS_KEY_FILE="$dev/server/current/tls.key" \
FLASHLIGHT_TLS_CLIENT_CA_FILE="$dev/server/current/client-ca.pem" \
FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS='["spiffe://dev.flashlight.local/orders"]' \
FLASHLIGHT_TLS_PROBE_CLIENT_URIS='["spiffe://dev.flashlight.local/probe"]' \
  "$dev/bin/flashlight"
```

In another terminal, set `dev` to the same development directory. Run the probe for a verified HTTPS request whose response must be 204.

```sh
FLASHLIGHT_PROBE_URL=https://127.0.0.1:8080/readyz \
FLASHLIGHT_PROBE_CA_FILE="$dev/probe/server-ca.pem" \
FLASHLIGHT_PROBE_CERT_FILE="$dev/probe/tls.crt" \
FLASHLIGHT_PROBE_KEY_FILE="$dev/probe/tls.key" \
  "$dev/bin/flashlight-probe"
```

For an HTTP status you can inspect directly, use a curl build with PEM client key support.

```sh
curl --silent --show-error --fail --max-time 5 --output /dev/null --write-out '%{http_code}\n' \
  --cacert "$dev/probe/server-ca.pem" --cert "$dev/probe/tls.crt" --key "$dev/probe/tls.key" \
  https://127.0.0.1:8080/readyz
```

Use the Document certificate for application calls. Issue additional credentials only for the roles you enable.

## Docker Compose development

Reuse the development certificates above. Save the following as `compose.yaml` in the repository root. The server certificate covers both `localhost` for host clients and `flashlight` for clients on the Compose network. Publish the port on host loopback. Bind mount stable directories read-only so the container can observe replacement files and symlinks inside them. [Docker bind mounts](https://docs.docker.com/engine/storage/bind-mounts/)

```yaml
services:
  flashlight:
    build: .
    ports:
      - "127.0.0.1:8080:8080"
    environment:
      FLASHLIGHT_LISTEN_ADDR: "0.0.0.0:8080"
      FLASHLIGHT_TLS_CERT_FILE: /tls/server/current/tls.crt
      FLASHLIGHT_TLS_KEY_FILE: /tls/server/current/tls.key
      FLASHLIGHT_TLS_CLIENT_CA_FILE: /tls/server/current/client-ca.pem
      FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS: '["spiffe://dev.flashlight.local/orders"]'
      FLASHLIGHT_TLS_PROBE_CLIENT_URIS: '["spiffe://dev.flashlight.local/probe"]'
      FLASHLIGHT_PROBE_URL: https://127.0.0.1:8080/readyz
      FLASHLIGHT_PROBE_CA_FILE: /tls/probe/server-ca.pem
      FLASHLIGHT_PROBE_CERT_FILE: /tls/probe/tls.crt
      FLASHLIGHT_PROBE_KEY_FILE: /tls/probe/tls.key
    volumes:
      - flashlight-data:/data
      - "${FLASHLIGHT_DEV_DIR:?generate the development certificates}/server:/tls/server:ro"
      - "${FLASHLIGHT_DEV_DIR:?generate the development certificates}/probe:/tls/probe:ro"
    healthcheck:
      test: ["CMD", "/usr/local/bin/flashlight-probe"]
      interval: 5s
      timeout: 5s
      retries: 5
    stop_grace_period: 30s
volumes:
  flashlight-data:
```

Stop the native Server before using the same host port. Give container UID/GID `65532:65532` read access to the two mounted directories. For this disposable example, the following permissions allow the container to read them while the private `0700` parent keeps them inaccessible to other unprivileged host users. Keep the PKI and Document credentials outside the mounts. Apply equivalent permissions to replacement files before publication.

```sh
chmod 0755 "$dev/server" "$dev/server/v1" "$dev/probe"
chmod 0644 "$dev/server/v1/tls.crt" "$dev/server/v1/tls.key" "$dev/server/v1/client-ca.pem" \
  "$dev/probe/server-ca.pem" "$dev/probe/tls.crt" "$dev/probe/tls.key"
docker compose build
docker compose run --rm --entrypoint /usr/local/bin/flashlight-init flashlight
docker compose up -d --wait
```

Run the initializer only on a new volume. Keep `flashlight-data` across container replacements on the same release. Check readiness with `docker compose exec -T flashlight /usr/local/bin/flashlight-probe` or the host `curl` command above. File-backed Compose secrets work for credentials you publish by recreating a consumer. Use the directory mounts above when testing live replacement. [Docker Compose secrets](https://docs.docker.com/compose/how-tos/use-secrets/)

### Exercise a server key rotation

For either development environment, issue a new key and cert under the same CA and publish the complete generation together. The example needs Python 3 for an atomic symlink switch on both Linux and macOS. Run it from the terminal where `issue_leaf` and `dev` are defined.

```sh
issue_leaf "$dev/server/v2" server serverAuth 'DNS:localhost,DNS:flashlight,IP:127.0.0.1'
cp "$dev/pki/ca.pem" "$dev/server/v2/client-ca.pem"
```

For Compose, give the container UID read access to the replacement files before publishing them.

```sh
chmod 0755 "$dev/server/v2"
chmod 0644 "$dev/server/v2/tls.crt" "$dev/server/v2/tls.key" "$dev/server/v2/client-ca.pem"
```

Publish the new generation.

```sh
ln -s v2 "$dev/server/next"
python3 -c 'import os, sys; os.replace(sys.argv[1], sys.argv[2])' \
  "$dev/server/next" "$dev/server/current"
```

Verify readiness with a fresh request and compare the served certificate's serial number with `openssl x509 -in "$dev/server/v2/tls.crt" -noout -serial`. Repeat until the new serial appears. With OpenSSL 3, read the served serial number using the following command.

```sh
openssl s_client -connect 127.0.0.1:8080 -verify_ip 127.0.0.1 -verify_return_error \
  -CAfile "$dev/probe/server-ca.pem" -cert "$dev/probe/tls.crt" -key "$dev/probe/tls.key" \
  </dev/null | openssl x509 -noout -serial
```

## Kubernetes production

Use a private PKI integrated with cert-manager or the platform's issuer. Use separate server and client trust bundles. Issue short-lived workload certificates and explicitly configure `privateKey.rotationPolicy: Always`. Choose a renewal window that leaves time to fix an issuance or delivery failure. Restrict issuer approval and Secret access so only authorized workloads can receive each URI. Enable Secret encryption at rest and least-privilege RBAC. Keep the issuer keys out of the workloads. [cert-manager Certificate resource](https://cert-manager.io/docs/usage/certificate/) · [Kubernetes Secret practices](https://kubernetes.io/docs/concepts/security/secrets-good-practices/)

Example server and probe Certificates for a Service named `flashlight` in namespace `data`. Replace the Issuer names and cluster DNS suffix with the deployment values. Ensure the server Issuer permits the loopback IP SAN for the local probe. Issue Document, metrics, and Admin certificates to the workloads that use them with `client auth` and their own approved URI.

```yaml
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: flashlight-server
  namespace: data
spec:
  secretName: flashlight-server-tls
  issuerRef:
    name: flashlight-server-pki
    kind: Issuer
  dnsNames:
    - flashlight.data.svc.cluster.local
  ipAddresses:
    - "127.0.0.1"
  usages: ["digital signature", "server auth"]
  duration: 168h
  renewBefore: 48h
  privateKey:
    rotationPolicy: Always
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: flashlight-probe
  namespace: data
spec:
  secretName: flashlight-probe-tls
  issuerRef:
    name: flashlight-client-pki
    kind: Issuer
  uris:
    - spiffe://prod.example.internal/flashlight/probe
  usages: ["digital signature", "client auth"]
  duration: 168h
  renewBefore: 48h
  privateKey:
    rotationPolicy: Always
```

Provision trust bundles independently of the leaf Secrets. The example expects two ConfigMaps, each with a `ca.pem` key. A trust-manager `Bundle` can distribute these public certificates to the required namespaces. Mount the whole directory for each Secret and ConfigMap. Kubernetes makes updates visible eventually and excludes mounts using `subPath` from updates. [Kubernetes Secret projection](https://kubernetes.io/docs/concepts/configuration/secret/#using-secrets-as-files-from-a-pod) · [trust-manager CA rotation](https://cert-manager.io/docs/trust/trust-manager/#performing-a-ca-rotation)

Use one Server per database PVC. Initialize or restore that PVC before starting the workload. Prefer `ReadWriteOncePod` where the storage driver supports it. The following Deployment keeps one replica and uses `Recreate` for configuration changes that require restarting. Set the image to a release with the reload and probe features and a matching database format. The Service below routes private traffic to the `https` port and preserves end-to-end TLS for authentication. [Kubernetes persistent volumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#access-modes)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: flashlight
  namespace: data
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: flashlight
  template:
    metadata:
      labels:
        app: flashlight
    spec:
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 30
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile: {type: RuntimeDefault}
      containers:
        - name: flashlight
          image: ghcr.io/anaregdesign/flashlight:RELEASE_TAG
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities: {drop: ["ALL"]}
          ports:
            - name: https
              containerPort: 8080
          env:
            - {name: FLASHLIGHT_LISTEN_ADDR, value: "0.0.0.0:8080"}
            - {name: FLASHLIGHT_TLS_CERT_FILE, value: /tls/server/tls.crt}
            - {name: FLASHLIGHT_TLS_KEY_FILE, value: /tls/server/tls.key}
            - {name: FLASHLIGHT_TLS_CLIENT_CA_FILE, value: /tls/client-trust/ca.pem}
            - {name: FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS, value: '["spiffe://prod.example.internal/orders"]'}
            - {name: FLASHLIGHT_TLS_PROBE_CLIENT_URIS, value: '["spiffe://prod.example.internal/flashlight/probe"]'}
            - {name: FLASHLIGHT_PROBE_URL, value: "https://127.0.0.1:8080/readyz"}
            - {name: FLASHLIGHT_PROBE_CA_FILE, value: /tls/server-trust/ca.pem}
            - {name: FLASHLIGHT_PROBE_CERT_FILE, value: /tls/probe/tls.crt}
            - {name: FLASHLIGHT_PROBE_KEY_FILE, value: /tls/probe/tls.key}
          volumeMounts:
            - {name: data, mountPath: /data}
            - {name: server-tls, mountPath: /tls/server, readOnly: true}
            - {name: client-trust, mountPath: /tls/client-trust, readOnly: true}
            - {name: probe-tls, mountPath: /tls/probe, readOnly: true}
            - {name: server-trust, mountPath: /tls/server-trust, readOnly: true}
          startupProbe:
            tcpSocket: {port: https}
            periodSeconds: 5
            failureThreshold: 60
          readinessProbe:
            exec:
              command: ["/usr/local/bin/flashlight-probe"]
            periodSeconds: 5
            timeoutSeconds: 5
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: flashlight-data
        - name: server-tls
          secret:
            secretName: flashlight-server-tls
            defaultMode: 0440
        - name: probe-tls
          secret:
            secretName: flashlight-probe-tls
            defaultMode: 0440
        - name: client-trust
          configMap:
            name: flashlight-client-trust
        - name: server-trust
          configMap:
            name: flashlight-server-trust
```

The exec readiness check goes straight to the local listener and requires a verified mTLS response with status 204. It works with the scratch image. Kubernetes' built-in HTTPS probe has no client certificate setting and skips server certificate verification. A credential or CA distribution failure takes the Pod out of service through readiness. After a storage fence, Flashlight exits and Kubernetes restarts the container. Set the startup budget and termination grace period using measured database open, drain, and close times. [Kubernetes probe configuration](https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/) · [Single-node operations](operations.md#supervised-recovery)

For a fresh installation, provision the PVC `flashlight-data` in namespace `data`. Apply the following Job once with the same image as the Deployment. Ensure the storage driver grants the configured UID/GID write access to the volume. For a restore, mount the verified archive and use `flashlight-restore` instead. [Restore drill](operations.md#restore-drill-and-cutover)

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: flashlight-init
  namespace: data
spec:
  backoffLimit: 0
  template:
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile: {type: RuntimeDefault}
      containers:
        - name: init
          image: ghcr.io/anaregdesign/flashlight:RELEASE_TAG
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities: {drop: ["ALL"]}
          command: ["/usr/local/bin/flashlight-init"]
          volumeMounts:
            - {name: data, mountPath: /data}
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: flashlight-data
---
apiVersion: v1
kind: Service
metadata:
  name: flashlight
  namespace: data
spec:
  type: ClusterIP
  selector:
    app: flashlight
  ports:
    - name: https
      port: 8080
      targetPort: https
```

Wait for `kubectl -n data wait --for=condition=complete --timeout=300s job/flashlight-init` and confirm both Certificates are Ready before applying the Deployment. Check the rollout and make a Document API call from an authorized workload over the Service. Restrict traffic to the Pod with your NetworkPolicy, including the intended client and monitoring sources.

## Rotate credentials

1. For a server leaf, let the PKI issue its replacement key and certificate before expiry and publish the pair together. Wait for delivery and verify the served certificate and a readiness or Document API call from a fresh TLS connection. Keep the existing approval policies and server SANs through renewal.
2. For a client leaf, issue a new key and certificate with the same URI under a currently trusted CA. Update the consumer's credentials and establish a new connection. Verify a call for the client's authorized role.
3. For a CA change, publish the old and new CA certificates in each affected verifier's bundle. Confirm that the Server and affected clients have loaded both CAs before switching their peers to the new issuer. Verify fresh connections with the new credentials, then remove the old CA from each verifier and confirm that a credential chaining only to the retired CA fails to connect. When clients use a static TLS config, deploy or reload the updated config before switching server certificates.

Monitor issuance failures and the expiry of the certificate served by the listener. Use a fresh verified connection for the expiry check because a Secret update only shows what was published. Flashlight logs `TLS credentials reloaded` on change and `TLS credential reload rejected` when it rejects invalid material. If a planned update fails, keep or republish the previous valid generation while correcting the replacement. Cutovers affect new TLS handshakes. Flashlight disables TLS session resumption, and already open connections keep the authentication established at their handshake.

For a compromised client key, new credentials for the same URI and issuer leave the old certificate usable until expiry. Remove the affected URI from the allowlist or remove its compromised issuer from the trust bundle, then drain and restart to disconnect established connections. For a compromised server key, use your PKI and client trust controls to stop acceptance of the compromised credential. Treat root or intermediate compromise as an emergency trust cutover.

## Go SDK

Give the application its client certificate chain, client key, and server CA bundle. Pass the resulting HTTP client to the SDK. Apply a suitable request deadline to each SDK call.

```go
package example

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"

	"github.com/anaregdesign/flashlight/sdk"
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
		RootCAs:      roots,
		Certificates: []tls.Certificate{certificate},
	}
	return sdk.NewClient(&http.Client{Transport: transport}, baseURL), nil
}
```

This example reads the files when it constructs the client. Recreate the client on renewal or roll the caller workload. If you swap transports in a process, stop routing new requests to the old client and close its idle connections. [Go SDK write examples](service-client-release.md#write-and-patch-with-json)

## Prometheus

Issue Prometheus a certificate matching the metrics URI allowlist and mount its key, certificate chain, and server trust bundle. Ensure the scraper is using the updated TLS files before retiring old trust.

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
