package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/documenttest"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

const (
	testDocumentClientURI = "spiffe://flashlight.test/services/app"
	testMetricsClientURI  = "spiffe://flashlight.test/services/prometheus"
	testProbeClientURI    = "spiffe://flashlight.test/services/probe"
)

func TestMutualTLSRolesAndCertificateReplacement(t *testing.T) {
	serverCert, serverKey, serverRoots := writeLoopbackCertificate(t)
	// The issuer also carries the application URI. It must not authorize a
	// leaf with a different URI.
	clients := newTestClientCA(t, testDocumentClientURI)
	otherCA := newTestClientCA(t, "spiffe://flashlight.test/issuers/other")
	now := time.Now()
	issue := func(ca testClientCA, identity string) tls.Certificate {
		return ca.issue(t, identity, now.Add(-time.Minute), now.Add(time.Hour))
	}
	app := newMTLSHTTPClient(t, serverRoots, issue(clients, testDocumentClientURI))
	monitor := newMTLSHTTPClient(t, serverRoots, issue(clients, testMetricsClientURI))
	probe := newMTLSHTTPClient(t, serverRoots, issue(clients, testProbeClientURI))
	denied := newMTLSHTTPClient(t, serverRoots, issue(clients, testDocumentClientURI+"/extra"))
	caFile := writeClientCAFile(t, clients.pem)
	baseEnv := map[string]string{
		"FLASHLIGHT_TLS_CERT_FILE":            serverCert,
		"FLASHLIGHT_TLS_KEY_FILE":             serverKey,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       caFile,
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["` + testDocumentClientURI + `"]`,
	}
	metricsEnv := maps.Clone(baseEnv)
	metricsEnv["FLASHLIGHT_TLS_METRICS_CLIENT_URIS"] = `["` + testMetricsClientURI + `"]`
	metricsEnv["FLASHLIGHT_TLS_PROBE_CLIENT_URIS"] = `["` + testProbeClientURI + `"]`
	baseURL, _ := startMTLSServer(t, metricsEnv)
	waitForMTLSReady(t, app, baseURL)

	appAPI := pbconnect.NewDocumentServiceClient(app, baseURL)
	const body = `{"active":true}`
	put := func(id string) *connect.Request[pb.ApplyRequest] {
		return connect.NewRequest(&pb.ApplyRequest{Namespace: "test",
			Batch: []*pb.Operation{{
				Key:             &pb.DocumentKey{Collection: "accounts", Id: id},
				CurrentDocument: &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: false}},
				Change:          &pb.Operation_Put{Put: &pb.Put{Body: documenttest.Object(body)}},
			}},
		})
	}
	get := func(id string) *connect.Request[pb.GetRequest] {
		return connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: &pb.DocumentKey{Collection: "accounts", Id: id}})
	}
	if _, err := appAPI.Apply(t.Context(), put("authorized")); err != nil {
		t.Fatalf("authorized Apply: %v", err)
	}
	page, err := appAPI.List(t.Context(), connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: "accounts"}))
	if err != nil || len(page.Msg.GetDocuments()) != 1 {
		t.Fatalf("authorized List: %v, %v", page, err)
	}

	checkMTLSStatus(t, monitor, baseURL+"/metrics", http.StatusOK)
	checkMTLSStatus(t, monitor, baseURL+"/livez", http.StatusNoContent)
	checkMTLSStatus(t, probe, baseURL+"/readyz", http.StatusNoContent)
	checkMTLSStatus(t, probe, baseURL+"/livez", http.StatusNoContent)
	checkMTLSStatus(t, probe, baseURL+"/metrics", http.StatusForbidden)
	checkMTLSStatus(t, app, baseURL+"/metrics", http.StatusForbidden)
	checkMTLSStatus(t, denied, baseURL+"/readyz", http.StatusForbidden)
	for _, client := range []*http.Client{monitor, probe, denied} {
		unauthorized := pbconnect.NewDocumentServiceClient(client, baseURL)
		request := put("unauthorized")
		request.Header().Set("X-Forwarded-Client-Cert", testDocumentClientURI)
		if _, err := unauthorized.Apply(t.Context(), request); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("denied Apply returned %v, want permission denied", err)
		}
	}
	if _, err := appAPI.Get(t.Context(), get("unauthorized")); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("rejected Apply changed storage: Get returned %v", err)
	}

	for name, sans := range map[string][]string{
		"missing URI":          nil,
		"duplicate URI":        {testDocumentClientURI, testDocumentClientURI},
		"ambiguous roles":      {testDocumentClientURI, testMetricsClientURI},
		"allowed and unlisted": {testDocumentClientURI, "spiffe://apps/other"},
		"query":                {testDocumentClientURI + "?override=true"},
		"wildcard":             {"spiffe://flashlight.test/services/*"},
	} {
		t.Run(name, func(t *testing.T) {
			cred := clients.issueSANs(t, now.Add(-time.Minute), now.Add(time.Hour), sans...)
			client := newMTLSHTTPClient(t, serverRoots, cred)
			checkMTLSStatus(t, client, baseURL+"/metrics", http.StatusUnauthorized)
			api := pbconnect.NewDocumentServiceClient(client, baseURL)
			request := get("authorized")
			request.Header().Set("X-Forwarded-Client-Cert", testDocumentClientURI)
			if _, err := api.Get(t.Context(), request); connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatalf("invalid identity: %v", err)
			}
		})
	}
	legacy := newMTLSHTTPClient(t, serverRoots, issue(clients, testDocumentClientURI))
	legacy.Transport.(*http.Transport).TLSClientConfig.MaxVersion = tls.VersionTLS12
	if response, err := legacy.Get(baseURL + "/livez"); err == nil {
		response.Body.Close()
		t.Fatal("accepted TLS 1.2")
	}

	expired := clients.issue(t, testDocumentClientURI, now.Add(-2*time.Hour), now.Add(-time.Hour))
	newAuthority := issue(otherCA, testDocumentClientURI)
	for _, test := range []struct {
		name        string
		certificate []tls.Certificate
	}{
		{name: "missing"},
		{name: "expired", certificate: []tls.Certificate{expired}},
		{name: "untrusted", certificate: []tls.Certificate{newAuthority}},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := newMTLSHTTPClient(t, serverRoots, test.certificate...)
			if response, err := client.Get(baseURL + "/livez"); err == nil {
				response.Body.Close()
				t.Fatalf("client completed HTTPS with status %d", response.StatusCode)
			}
		})
	}

	replacement := newMTLSHTTPClient(t, serverRoots, issue(clients, testDocumentClientURI))
	rotatedAPI := pbconnect.NewDocumentServiceClient(replacement, baseURL)
	response, err := rotatedAPI.Get(t.Context(), get("authorized"))
	if err != nil || !proto.Equal(documenttest.Fields(response.Msg.GetDocument()), documenttest.Object(body)) {
		t.Fatalf("Get using replacement certificate: %v, %v", response, err)
	}

	overlap := append(append([]byte(nil), clients.pem...), otherCA.pem...)
	newServerCert, newServerKey, newServerRoots := writeLoopbackCertificate(t)
	publishTLSFile(t, serverCert, readTLSFile(t, newServerCert))
	publishTLSFile(t, serverKey, readTLSFile(t, newServerKey))
	publishTLSFile(t, caFile, overlap)

	newAuthorityApp := newMTLSHTTPClient(t, newServerRoots, newAuthority)
	check := func(client *http.Client) (int, int, error) {
		client.CloseIdleConnections()
		response, err := client.Get(baseURL + "/readyz")
		if err != nil {
			return 0, 0, err
		}
		response.Body.Close()
		return response.StatusCode, response.ProtoMajor, nil
	}
	waitForTLSRevision(t, func() bool {
		status, protocol, err := check(newAuthorityApp)
		return err == nil && status == http.StatusNoContent && protocol == 2
	})

	oldAuthorityApp := newMTLSHTTPClient(t, newServerRoots, issue(clients, testDocumentClientURI))
	// A second fresh connection must not resume the first TLS session.
	config := oldAuthorityApp.Transport.(*http.Transport).TLSClientConfig
	config.MaxVersion = tls.VersionTLS13
	config.ClientSessionCache = tls.NewLRUClientSessionCache(1)
	for range 2 {
		oldAuthorityApp.CloseIdleConnections()
		response, err := oldAuthorityApp.Get(baseURL + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent || response.TLS.DidResume {
			t.Fatalf("old CA during overlap = HTTP %d, resumed=%t", response.StatusCode, response.TLS.DidResume)
		}
	}

	publishTLSFile(t, caFile, otherCA.pem)
	waitForTLSRevision(t, func() bool {
		_, _, err := check(oldAuthorityApp)
		return err != nil
	})
	if status, protocol, err := check(newAuthorityApp); err != nil || status != http.StatusNoContent || protocol != 2 {
		t.Fatalf("new CA after retiring old CA = HTTP %d, HTTP/%d, %v", status, protocol, err)
	}
	newAuthorityAPI := pbconnect.NewDocumentServiceClient(newAuthorityApp, baseURL)
	response, err = newAuthorityAPI.Get(t.Context(), get("authorized"))
	if err != nil || !proto.Equal(documenttest.Fields(response.Msg.GetDocument()), documenttest.Object(body)) {
		t.Fatalf("Get after server key and CA rotation: %v, %v", response, err)
	}
}

func readTLSFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func publishTLSFile(t *testing.T, path string, data []byte) {
	t.Helper()
	next := path + ".next"
	if err := os.WriteFile(next, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
}

func waitForTLSRevision(t *testing.T, applied func() bool) {
	t.Helper()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for !applied() {
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatal("TLS revision did not take effect")
		}
	}
}

func TestMutualTLSRejectsInvalidSettingsBeforeOpeningNamespace(t *testing.T) {
	serverCert, serverKey, _ := writeLoopbackCertificate(t)
	ca := newTestClientCA(t, testDocumentClientURI)
	caFile := writeClientCAFile(t, ca.pem)
	corrupt := writeClientCAFile(t, append(append([]byte(nil), ca.pem...), []byte("invalid PEM")...))
	now := time.Now()
	leaf := ca.issue(t, testDocumentClientURI, now.Add(-time.Minute), now.Add(time.Hour))
	leafFile := writeClientCAFile(t, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Certificate[0]}))
	documentURIs := `["` + testDocumentClientURI + `"]`
	for _, test := range []struct {
		name, message string
		withTLS       bool
		settings      map[string]string
	}{
		{"no server TLS", "FLASHLIGHT_TLS_CERT_FILE is required", false, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE": caFile, "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
		}},
		{"no client CA", "FLASHLIGHT_TLS_CLIENT_CA_FILE is required", true, map[string]string{"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs}},
		{"no document identity", "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS is required", true, map[string]string{"FLASHLIGHT_TLS_CLIENT_CA_FILE": caFile}},
		{"empty configured CA", "must not be empty", true, map[string]string{"FLASHLIGHT_TLS_CLIENT_CA_FILE": ""}},
		{"relative identity", "absolute URI", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE": caFile, "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["/service"]`,
		}},
		{"overlapping roles", "must be disjoint", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE":       caFile,
			"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
			"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":  documentURIs,
		}},
		{"overlapping probe role", "must be disjoint", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE":       caFile,
			"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
			"FLASHLIGHT_TLS_PROBE_CLIENT_URIS":    documentURIs,
		}},
		{"missing CA file", "read client CA bundle", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE": caFile + ".missing", "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
		}},
		{"invalid CA bundle", "load client CA bundle", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE": corrupt, "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
		}},
		{"leaf as CA", "cannot sign certificates", true, map[string]string{
			"FLASHLIGHT_TLS_CLIENT_CA_FILE": leafFile, "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": documentURIs,
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := make(map[string]string)
			if test.withTLS {
				values["FLASHLIGHT_TLS_CERT_FILE"] = serverCert
				values["FLASHLIGHT_TLS_KEY_FILE"] = serverKey
			}
			maps.Copy(values, test.settings)
			err := serve(t.Context(), testEnv(values), func(string, string) (net.Listener, error) {
				t.Error("server attempted to listen with invalid mTLS settings")
				return nil, errors.New("unexpected listen")
			}, failOnNamespaceOpen(t))
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("startup error = %v, want %q", err, test.message)
			}
		})
	}
}

type testClientCA struct {
	certificate *x509.Certificate
	key         ed25519.PrivateKey
	pem         []byte
}

func newTestClientCA(t *testing.T, identity string) testClientCA {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: identity},
		NotBefore:             now.Add(-3 * time.Hour),
		NotAfter:              now.Add(2 * time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		URIs:                  []*url.URL{testClientURI(t, identity)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testClientCA{certificate, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

func (ca testClientCA) issue(t *testing.T, identity string, notBefore, notAfter time.Time) tls.Certificate {
	return ca.issueSANs(t, notBefore, notAfter, identity)
}

func (ca testClientCA) issueSANs(t *testing.T, notBefore, notAfter time.Time, identities ...string) tls.Certificate {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		NotBefore:   notBefore,
		NotAfter:    notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	for _, identity := range identities {
		template.URIs = append(template.URIs, testClientURI(t, identity))
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.certificate, public, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func testClientURI(t *testing.T, identity string) *url.URL {
	t.Helper()
	uri, err := url.Parse(identity)
	if err != nil {
		t.Fatal(err)
	}
	return uri
}

func writeClientCAFile(t *testing.T, contents []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "client-ca.pem")
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newMTLSHTTPClient(t *testing.T, roots *x509.CertPool, certificates ...tls.Certificate) *http.Client {
	t.Helper()
	config := &tls.Config{RootCAs: roots}
	if len(certificates) != 0 {
		// Send explicitly even if the advertised issuers or lifetime would
		// make the client skip selection. Exercise server verification.
		config.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &certificates[0], nil
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second}
}

func startMTLSServer(t *testing.T, values map[string]string) (string, func() error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().String()
	values = maps.Clone(values)
	values["FLASHLIGHT_LISTEN_ADDR"] = address
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	open := testOpener(t, func() {})
	go func() {
		done <- serve(ctx, testEnv(values), func(string, string) (net.Listener, error) { return listener, nil }, open)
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
			t.Error(err)
		}
	})
	return "https://" + address, stop
}

func waitForMTLSReady(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/readyz", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(request)
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode == http.StatusNoContent {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("server did not become ready: %v", err)
		case <-ticker.C:
		}
	}
}

func checkMTLSStatus(t *testing.T, client *http.Client, url string, expected int) {
	t.Helper()
	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != expected {
		t.Fatalf("GET %s = HTTP %d, want %d", url, response.StatusCode, expected)
	}
}

// testServingCredentials supplies separate data and metrics credentials.
func testServingCredentials(t *testing.T) (map[string]string, *http.Client, *http.Client) {
	t.Helper()
	cert, key, roots := writeLoopbackCertificate(t)
	ca := newTestClientCA(t, "spiffe://flashlight.test/issuer")
	issue := func(identity string) *http.Client {
		return newMTLSHTTPClient(t, roots, ca.issue(t, identity, time.Now().Add(-time.Minute), time.Now().Add(time.Hour)))
	}
	return map[string]string{
		"FLASHLIGHT_TLS_CERT_FILE":            cert,
		"FLASHLIGHT_TLS_KEY_FILE":             key,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       writeClientCAFile(t, ca.pem),
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["` + testDocumentClientURI + `"]`,
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":  `["` + testMetricsClientURI + `"]`,
	}, issue(testDocumentClientURI), issue(testMetricsClientURI)
}
