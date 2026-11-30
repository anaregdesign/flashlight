# Mutual TLS for service clients

Enable mutual TLS on the Flashlight listener with a server certificate and key, a client CA bundle, and at least one application identity. Use server and client certificates from your deployment PKI. A connection requires a client certificate valid for TLS client authentication. Flashlight checks the verified leaf certificate for a URI Subject Alternative Name (SAN) that exactly matches a configured identity.

**Flashlight maintains no backward compatibility in any `v0.*.*` release, including patch releases.** TLS settings, identity rules, and RPC contracts can change. Use the setup instructions for the deployed release.

The client CA bundle contains one or more PEM CA certificates. Use client trust anchors whose issuance policy restricts each URI SAN to its intended workload. Give each service instance its own certificate and private key. Instances of the same service can use the same URI SAN.

- Set `FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS` to a JSON array of service identities allowed to use the Document API.
- Set `FLASHLIGHT_TLS_METRICS_CLIENT_URIS` to a JSON array of monitoring identities allowed to scrape `/metrics`. In mTLS mode, at least one monitoring identity is required to enable scraping.
- Keep the application and monitoring allowlists disjoint. Either role can request `/readyz` and `/livez`.

## Server container

Build the image from the `main` branch. Initialize a named volume and reuse it for subsequent starts of the same image.

```sh
docker build --tag flashlight:local .
docker volume create flashlight-data
docker run --rm --entrypoint /usr/local/bin/flashlight-init \
  --mount type=volume,source=flashlight-data,target=/data \
  flashlight:local

docker run --rm --name flashlight \
  --publish 127.0.0.1:8080:8080 \
  --mount type=volume,source=flashlight-data,target=/data \
  --mount "type=bind,source=$(pwd)/tls,target=/tls,readonly" \
  --env FLASHLIGHT_LISTEN_ADDR=0.0.0.0:8080 \
  --env FLASHLIGHT_TLS_CERT_FILE=/tls/server.pem \
  --env FLASHLIGHT_TLS_KEY_FILE=/tls/server-key.pem \
  --env FLASHLIGHT_TLS_CLIENT_CA_FILE=/tls/client-ca.pem \
  --env 'FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS=["spiffe://example.internal/services/orders"]' \
  --env 'FLASHLIGHT_TLS_METRICS_CLIENT_URIS=["spiffe://example.internal/services/prometheus"]' \
  flashlight:local
```

The server certificate must cover the DNS name or IP address that clients use. Include any required intermediate certificates with the server certificate. Give the container's UID and GID `65532` read access to its TLS files and restrict access to the private key. Mount only the server's own key and its trust material into the server container.

## Go SDK

Give the application its client certificate chain, client key, and server CA bundle. Pass the resulting HTTP client to the SDK. Create a request context with an appropriate deadline when calling the SDK.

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

With the configured client, pass a JSON object string to `Put` or `Patch`. [Go SDK write examples](service-client-release.md#write-and-patch-with-json)

## Prometheus and operational probes

Use a certificate issued to the monitoring URI SAN configured on Flashlight. Install the CA that verifies the server certificate, then configure the scrape job.

```yaml
scrape_configs:
  - job_name: flashlight
    scheme: https
    tls_config:
      ca_file: /etc/prometheus/flashlight/server-ca.pem
      cert_file: /etc/prometheus/flashlight/client.pem
      key_file: /etc/prometheus/flashlight/client-key.pem
    static_configs:
      - targets: ["flashlight.internal:8080"]
```

Configure the supervisor's probes to use HTTPS, verify the server certificate, and present a client certificate for one of the allowed identities.

## Rotate credentials

- For a client certificate issued to the same URI SAN by a currently trusted CA, update that client's certificate and key, then establish a new TLS connection. Flashlight can continue running.
- For a client CA rotation, place both the old and new CA certificates in the server bundle and restart Flashlight. Deploy the new client certificates, verify Document API calls and Prometheus scrapes, then remove the old CA and restart Flashlight again.
- Flashlight loads server credentials, client CA certificates and identity allowlists at startup. Restart on the same data volume after changing them. For a server CA change, distribute trust for the replacement server CA to clients before switching the server certificate.
