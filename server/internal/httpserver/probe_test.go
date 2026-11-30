package httpserver

import (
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
	dir := t.TempDir()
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
	settings := ProbeConfig{
		URL:      probeURL,
		CAFile:   write("server-ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
		CertFile: write("probe-cert.pem", clientCertificate),
		KeyFile:  write("probe-key.pem", clientKey),
	}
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
