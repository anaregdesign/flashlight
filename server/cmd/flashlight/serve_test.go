package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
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
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

func TestServeClosesStorageOnBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	lookup := testEnv(map[string]string{"FLASHLIGHT_LISTEN_ADDR": listener.Addr().String()})
	closed := false
	if err := serve(t.Context(), lookup, net.Listen, testOpener(t, func() { closed = true })); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("serve with occupied listener = %v, want address in use", err)
	}
	if !closed {
		t.Fatal("storage client was not closed on bind failure")
	}
}

func TestServeRejectsPlaintextOutsideLoopback(t *testing.T) {
	lookup := testEnv(map[string]string{"FLASHLIGHT_LISTEN_ADDR": "0.0.0.0:0"})
	err := serve(t.Context(), lookup, func(string, string) (net.Listener, error) {
		t.Error("serve tried to bind a plaintext listener outside loopback")
		return nil, errors.New("unexpected listen call")
	}, failOnDatabaseOpen(t))
	if err == nil || !strings.Contains(err.Error(), "outside loopback requires TLS") {
		t.Fatalf("serve with a plaintext listener outside loopback returned %v", err)
	}
}

func TestServeRejectsInvalidCertificateBeforeBinding(t *testing.T) {
	root := t.TempDir()
	certFile := filepath.Join(root, "missing-cert.pem")
	keyFile := filepath.Join(root, "missing-key.pem")
	lookup := testEnv(map[string]string{
		"FLASHLIGHT_LISTEN_ADDR":   "127.0.0.1:0",
		"FLASHLIGHT_TLS_CERT_FILE": certFile,
		"FLASHLIGHT_TLS_KEY_FILE":  keyFile,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := serve(ctx, lookup, func(string, string) (net.Listener, error) {
		t.Error("server attempted to listen before loading its certificate")
		return nil, errors.New("unexpected listen call")
	}, failOnDatabaseOpen(t))
	var pathErr *os.PathError
	if !errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != certFile {
		t.Fatalf("serve with a missing certificate returned %v, want missing %s", err, certFile)
	}
}

func TestServeAssembledApplicationAndGracefulShutdown(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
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

	values := map[string]string{
		"FLASHLIGHT_LISTEN_ADDR":           address,
		"FLASHLIGHT_HTTP_MAX_HEADER_BYTES": "1024",
	}
	httpClient := &http.Client{Timeout: 500 * time.Millisecond}
	if scheme == "https" {
		certFile, keyFile, rootCAs := writeLoopbackCertificate(t)
		values["FLASHLIGHT_TLS_CERT_FILE"] = certFile
		values["FLASHLIGHT_TLS_KEY_FILE"] = keyFile
		httpClient.Transport = &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: rootCAs},
			ForceAttemptHTTP2: true,
		}
	}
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
	baseURL := scheme + "://" + address
	client := pbconnect.NewDocumentServiceClient(httpClient, baseURL)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := client.Get(deadline, connect.NewRequest(&pb.GetRequest{Database: "test",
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
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("%s = HTTP %d, want 204", path, response.StatusCode)
		}
	}

	request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpClient.Do(request)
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
	if scheme == "https" && response.ProtoMajor != 2 {
		t.Fatalf("TLS connection used %s, want HTTP/2", response.Proto)
	}
	if scheme == "http" {
		request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+"/livez", nil)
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

func testOpener(t *testing.T, closeStore func()) func(context.Context, config.Server, *metrics.Metrics) (databases, func(), error) {
	t.Helper()
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, nil, nil); err != nil {
		t.Fatalf("initialize keyspace: %v", err)
	}
	return func(ctx context.Context, _ config.Server, observer *metrics.Metrics) (databases, func(), error) {
		store, err := hitchstore.Open(ctx, space, observer)
		return databases{"test": store}, closeStore, err
	}
}

func failOnDatabaseOpen(t *testing.T) func(context.Context, config.Server, *metrics.Metrics) (databases, func(), error) {
	t.Helper()
	return func(context.Context, config.Server, *metrics.Metrics) (databases, func(), error) {
		t.Error("attempted to open database with invalid listener configuration")
		return nil, nil, errors.New("unexpected database open")
	}
}

func testEnv(values map[string]string) config.Lookup {
	defaults := map[string]string{
		"FLASHLIGHT_DATABASES":       `["test"]`,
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

func TestServeRejectsUninitializedDatabase(t *testing.T) {
	err := serve(t.Context(), testEnv(nil), func(string, string) (net.Listener, error) {
		t.Error("server attempted to listen on an uninitialized keyspace")
		return nil, errors.New("unexpected listen call")
	}, func(ctx context.Context, _ config.Server, observer *metrics.Metrics) (databases, func(), error) {
		store, err := hitchstore.Open(ctx, hitchtest.New(), observer)
		return databases{"test": store}, nil, err
	})
	if !errors.Is(err, hitchstore.ErrUninitialized) {
		t.Fatalf("open uninitialized database: %v", err)
	}
}
