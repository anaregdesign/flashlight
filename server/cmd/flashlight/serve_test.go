package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func TestServeClosesStorageOnBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	values, _, _ := testServingCredentials(t)
	values["FLASHLIGHT_LISTEN_ADDR"] = listener.Addr().String()
	lookup := testEnv(values)
	closed := false
	if err := serve(t.Context(), lookup, net.Listen, testOpener(t, func() { closed = true })); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("serve with occupied listener = %v, want address in use", err)
	}
	if !closed {
		t.Fatal("storage client was not closed on bind failure")
	}
}

func TestServeRejectsPlaintext(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8080", "0.0.0.0:8080"} {
		lookup := testEnv(map[string]string{"FLASHLIGHT_LISTEN_ADDR": addr})
		err := serve(t.Context(), lookup, func(string, string) (net.Listener, error) {
			t.Error("serve tried to bind a plaintext listener")
			return nil, errors.New("unexpected listen call")
		}, failOnNamespaceOpen(t))
		if err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_TLS_CERT_FILE is required") {
			t.Fatalf("serve with a plaintext listener returned %v", err)
		}
	}

}

func TestServeRejectsInvalidCertificateBeforeBinding(t *testing.T) {
	root := t.TempDir()
	certFile := filepath.Join(root, "missing-cert.pem")
	keyFile := filepath.Join(root, "missing-key.pem")
	lookup := testEnv(map[string]string{
		"FLASHLIGHT_LISTEN_ADDR":              "127.0.0.1:8080",
		"FLASHLIGHT_TLS_CERT_FILE":            certFile,
		"FLASHLIGHT_TLS_KEY_FILE":             keyFile,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       "missing-ca.pem",
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["spiffe://apps/app"]`,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := serve(ctx, lookup, func(string, string) (net.Listener, error) {
		t.Error("server attempted to listen before loading its certificate")
		return nil, errors.New("unexpected listen call")
	}, failOnNamespaceOpen(t))
	var pathErr *os.PathError
	if !errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != certFile {
		t.Fatalf("serve with a missing certificate returned %v, want missing %s", err, certFile)
	}
}

func TestServeAssembledApplicationAndGracefulShutdown(t *testing.T) {
	for _, scheme := range []string{"http1", "http2"} {
		t.Run(scheme, func(t *testing.T) {
			testServeAssembledApplicationAndGracefulShutdown(t, scheme)
		})
	}
}

func testServeAssembledApplicationAndGracefulShutdown(t *testing.T, scheme string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()

	values, httpClient, monitor := testServingCredentials(t)
	values["FLASHLIGHT_LISTEN_ADDR"] = address
	values["FLASHLIGHT_HTTP_MAX_HEADER_BYTES"] = "1024"
	if scheme == "http1" {
		protocols := new(http.Protocols)
		protocols.SetHTTP1(true)
		httpClient.Transport.(*http.Transport).Protocols = protocols
		monitor.Transport.(*http.Transport).Protocols = protocols
	}
	defer monitor.CloseIdleConnections()
	defer httpClient.CloseIdleConnections()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	closed := false
	open := testOpener(t, func() { closed = true })
	go func() {
		done <- serve(ctx, testEnv(values), func(string, string) (net.Listener, error) {
			return listener, nil
		}, open)
	}()
	stop := sync.OnceValue(func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(12 * time.Second):
			return errors.New("server did not shut down")
		}
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("server shutdown: %v", err)
		}
	})

	deadline, endProbe := context.WithTimeout(ctx, 5*time.Second)
	defer endProbe()
	baseURL := "https://" + address
	client := pbconnect.NewDocumentServiceClient(httpClient, baseURL)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := client.Get(deadline, connect.NewRequest(&pb.GetRequest{Namespace: "test",
			Key: &pb.DocumentKey{Collection: "probe", Id: "ready"},
		}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("server did not become ready: %v", err)
		case <-ticker.C:
		}
	}
	for _, path := range []string{"/readyz", "/livez"} {
		request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := httpClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s = HTTP %d, want 404", path, response.StatusCode)
		}
	}

	request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := monitor.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `flashlight_hitch_keyspace_ready 1`) {
		t.Fatalf("assembled metrics endpoint returned HTTP %d without healthy storage gauge", response.StatusCode)
	}
	if scheme == "http2" && response.ProtoMajor != 2 {
		t.Fatalf("TLS connection used %s, want HTTP/2", response.Proto)
	}
	if scheme == "http1" {
		request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+"/metrics", nil)
		if err != nil {
			t.Fatal(err)
		}
		// Exceed both the configured limit and net/http's buffering allowance.
		request.Header.Set("X-Test-Header", strings.Repeat("x", 32<<10))
		response, err := httpClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
			t.Fatalf("request above configured header limit = HTTP %d, want 431", response.StatusCode)
		}
	}

	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("storage client was not closed after HTTP shutdown")
	}
}

func writeLoopbackCertificate(t *testing.T) (certFile, keyFile string, rootCAs *x509.CertPool) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	certificate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, certificate, certificate, publicKey, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	rootCAs = x509.NewCertPool()
	if !rootCAs.AppendCertsFromPEM(certPEM) {
		t.Fatal("add loopback certificate to the client trust store")
	}
	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, rootCAs
}

func testOpener(t *testing.T, closeStore func()) func(config.Server) ([]hitchstore.Keyspace, func(), error) {
	t.Helper()
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, nil, nil); err != nil {
		t.Fatalf("initialize keyspace: %v", err)
	}
	return func(config.Server) ([]hitchstore.Keyspace, func(), error) {
		return []hitchstore.Keyspace{space}, closeStore, nil
	}
}

func failOnNamespaceOpen(t *testing.T) func(config.Server) ([]hitchstore.Keyspace, func(), error) {
	t.Helper()
	return func(config.Server) ([]hitchstore.Keyspace, func(), error) {
		t.Error("attempted to open namespace with invalid listener configuration")
		return nil, nil, errors.New("unexpected namespace open")
	}
}

func testEnv(values map[string]string) config.Lookup {
	defaults := map[string]string{
		"FLASHLIGHT_NAMESPACES":      `["test"]`,
		"FLASHLIGHT_HITCH_MODE":      "direct",
		"FLASHLIGHT_HITCH_SEEDS":     "1=https://one:8443,2=https://two:8443,3=https://three:8443",
		"FLASHLIGHT_HITCH_CA_FILE":   "/unused/ca.pem",
		"FLASHLIGHT_HITCH_CERT_FILE": "/unused/coordinator.pem",
		"FLASHLIGHT_HITCH_KEY_FILE":  "/unused/coordinator.key",
	}
	return func(name string) (string, bool) {
		value, ok := values[name]
		if !ok {
			value, ok = defaults[name]
		}
		return value, ok
	}
}

func TestServeRejectsUninitializedNamespace(t *testing.T) {
	closed := 0
	values, _, _ := testServingCredentials(t)
	err := serve(t.Context(), testEnv(values), func(string, string) (net.Listener, error) {
		t.Error("server attempted to listen on an uninitialized keyspace")
		return nil, errors.New("unexpected listen call")
	}, func(config.Server) ([]hitchstore.Keyspace, func(), error) {
		return []hitchstore.Keyspace{hitchtest.New()}, func() { closed++ }, nil
	})
	if closed != 1 {
		t.Fatalf("storage closed %d times on Open failure", closed)
	}
	if !errors.Is(err, hitchstore.ErrUninitialized) {
		t.Fatalf("open uninitialized namespace: %v", err)
	}
}
