package httpserver

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeReadiness(t *testing.T) {
	clientCertificate, clientKey := probeTestClient(t)
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(clientCertificate) {
		t.Fatal("load probe identity into client CA pool")
	}
	var status atomic.Int32
	var redirected atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if status.Load() == http.StatusTemporaryRedirect {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(int(status.Load()))
	})
	mux.HandleFunc("GET /elsewhere", func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clientCAs}
	server.StartTLS()
	t.Cleanup(server.Close)

	settings := probeSettings(t, server, clientCertificate, clientKey)
	status.Store(http.StatusNoContent)
	if err := ProbeReadiness(t.Context(), settings); err != nil {
		t.Fatalf("ready mTLS server: %v", err)
	}
	status.Store(http.StatusServiceUnavailable)
	if err := ProbeReadiness(t.Context(), settings); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("unready mTLS server: %v", err)
	}
	status.Store(http.StatusTemporaryRedirect)
	if err := ProbeReadiness(t.Context(), settings); err == nil || !strings.Contains(err.Error(), "HTTP 307") || redirected.Load() {
		t.Fatalf("redirected mTLS server: %v, followed=%t", err, redirected.Load())
	}
	settings.CAFile = settings.CertFile
	var untrusted x509.UnknownAuthorityError
	if err := ProbeReadiness(t.Context(), settings); !errors.As(err, &untrusted) {
		t.Fatalf("untrusted mTLS server: %v", err)
	}
}

func TestProbeRequiresClientCertificateInHandshake(t *testing.T) {
	cert, key := probeTestClient(t)
	leaf, _ := pem.Decode(cert)
	for _, test := range []struct {
		name       string
		clientAuth tls.ClientAuthType
	}{
		{"server-only", tls.NoClientCert},
		{"requests but does not verify", tls.RequestClientCert},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.clientAuth == tls.RequestClientCert {
					if peers := r.TLS.PeerCertificates; len(peers) == 0 || !bytes.Equal(peers[0].Raw, leaf.Bytes) {
						http.Error(w, "missing configured probe certificate", http.StatusBadRequest)
						return
					}
					if r.ProtoMajor != 2 {
						http.Error(w, "expected HTTP/2", http.StatusBadRequest)
						return
					}
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			server.TLS = &tls.Config{ClientAuth: test.clientAuth}
			server.EnableHTTP2 = true
			server.StartTLS()
			t.Cleanup(server.Close)

			settings := probeSettings(t, server, cert, key)
			err := ProbeReadiness(t.Context(), settings)
			if test.clientAuth == tls.NoClientCert {
				if err == nil || !strings.Contains(err.Error(), "did not request a client certificate") {
					t.Fatalf("server-only TLS readiness: %v", err)
				}
			} else if err != nil {
				t.Fatalf("client certificate was requested and used without client CA verification: %v", err)
			}
		})
	}
}

func probeSettings(t *testing.T, server *httptest.Server, cert, key []byte) ProbeConfig {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	probeURL, err := url.Parse(server.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	return ProbeConfig{
		URL:      probeURL,
		CAFile:   write("server-ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
		CertFile: write("probe-cert.pem", cert),
		KeyFile:  write("probe-key.pem", key),
	}
}

func probeTestClient(t *testing.T) (certificatePEM, keyPEM []byte) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test probe"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, public, private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
}
