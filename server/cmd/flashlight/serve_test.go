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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestServeReleasesDirectoryOnBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	lookup := testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": dir, "FLASHLIGHT_LISTEN_ADDR": listener.Addr().String()})
	if err := run(t.Context(), lookup, io.Discard); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("serve with occupied listener = %v, want address in use", err)
	}
	assertDirectoryReleased(t, dir)
}

func TestRunRejectsInvalidOperationBeforeReadingOtherSettings(t *testing.T) {
	for _, test := range []struct {
		name      string
		operation string
	}{
		{"empty", ""},
		{"unknown", "unknown"},
		{"trailing space", "init "},
		{"wrong capitalization", "Serve"},
		{"legacy index subcommand", "index create"},
	} {
		t.Run(test.name, func(t *testing.T) {
			lookup := func(name string) (string, bool) {
				if name != "FLASHLIGHT_OPERATION" {
					t.Fatalf("looked up %s for an invalid operation", name)
				}
				return test.operation, true
			}
			if err := run(t.Context(), lookup, io.Discard); err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_OPERATION") {
				t.Fatalf("run with invalid operation = %v, want a FLASHLIGHT_OPERATION error", err)
			}
		})
	}
}

func TestServeRejectsPlaintextOutsideLoopback(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	lookup := testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": dir, "FLASHLIGHT_LISTEN_ADDR": "0.0.0.0:0"})
	err := serve(t.Context(), lookup, func(string, string) (net.Listener, error) {
		t.Error("serve tried to bind a plaintext listener outside loopback")
		return nil, errors.New("unexpected listen call")
	})
	if err == nil || !strings.Contains(err.Error(), "outside loopback requires TLS") {
		t.Fatalf("serve with a plaintext listener outside loopback returned %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat database after rejected configuration returned %v, want not exist", err)
	}
}

func TestServeRejectsInvalidCertificateBeforeBinding(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "db")
	initTestDatabase(t, dir)
	certFile := filepath.Join(root, "missing-cert.pem")
	keyFile := filepath.Join(root, "missing-key.pem")
	lookup := testEnv(map[string]string{
		"FLASHLIGHT_DATA_DIR":      dir,
		"FLASHLIGHT_LISTEN_ADDR":   "127.0.0.1:0",
		"FLASHLIGHT_TLS_CERT_FILE": certFile,
		"FLASHLIGHT_TLS_KEY_FILE":  keyFile,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := serve(ctx, lookup, func(string, string) (net.Listener, error) {
		t.Error("server attempted to listen before loading its certificate")
		return nil, errors.New("unexpected listen call")
	})
	var pathErr *os.PathError
	if !errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != certFile {
		t.Fatalf("serve with a missing certificate returned %v, want missing %s", err, certFile)
	}
	assertDirectoryReleased(t, dir)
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

	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	values := map[string]string{
		"FLASHLIGHT_DATA_DIR":                      dir,
		"FLASHLIGHT_LISTEN_ADDR":                   address,
		"FLASHLIGHT_HTTP_MAX_HEADER_BYTES":         "1024",
		"FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES": "3145728",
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
	go func() {
		done <- serve(ctx, testEnv(values), func(string, string) (net.Listener, error) {
			return listener, nil
		})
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
	client := flashlightv1connect.NewDocumentServiceClient(httpClient, baseURL)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := client.Get(deadline, connect.NewRequest(&flashlightv1.GetRequest{
			Key: &flashlightv1.DocumentKey{Collection: "probe", Id: "ready"},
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
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `flashlight_storage_fenced 0`) {
		t.Fatalf("assembled metrics endpoint returned HTTP %d without healthy storage gauge", response.StatusCode)
	}
	_, cacheSample, _ := strings.Cut(string(body), "\ntarp_cache_limit_bytes ")
	cacheValue, _, _ := strings.Cut(cacheSample, "\n")
	if budget, err := strconv.ParseFloat(cacheValue, 64); err != nil || budget != 3<<20 {
		t.Fatalf("cache budget sample = %q, want %d bytes", cacheValue, 3<<20)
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
	assertDirectoryReleased(t, dir)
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

func assertDirectoryReleased(t *testing.T, dir string) {
	t.Helper()
	store, err := (tarpstore.Options{}).OpenExistingWithObserver(t.Context(), dir, nil)
	if err != nil {
		t.Fatalf("reopen directory after server shutdown: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func initTestDatabase(t *testing.T, dir string) {
	t.Helper()
	if err := run(t.Context(), withTestOperation("init", dbTestEnv(dir)), io.Discard); err != nil {
		t.Fatalf("initialize database: %v", err)
	}
}

func testEnv(values map[string]string) config.Lookup {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func withTestOperation(operation string, lookup config.Lookup) config.Lookup {
	return func(name string) (string, bool) {
		if name == "FLASHLIGHT_OPERATION" {
			return operation, true
		}
		return lookup(name)
	}
}

func dbTestEnv(dir string) config.Lookup {
	return testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": dir})
}

func TestServeRejectsUninitializedDatabase(t *testing.T) {
	for _, empty := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "db")
		if empty {
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		err := serve(t.Context(), dbTestEnv(dir), func(string, string) (net.Listener, error) {
			t.Error("server attempted to listen on an uninitialized database")
			return nil, errors.New("unexpected listen call")
		})
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("open uninitialized database, empty=%v: %v", empty, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "LOCK")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("stat LOCK after refusal, empty=%v: %v", empty, err)
		}
	}
}
