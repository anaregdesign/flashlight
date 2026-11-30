package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

type rpcExpectation struct {
	status int
	code   string
	reader bool
}

func TestRPCContractMutualTLS(t *testing.T) {
	const readerURI = "spiffe://flashlight.test/admin/reader"
	const operatorURI = "spiffe://flashlight.test/admin/operator"
	database := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, database)
	cert, key, roots := writeLoopbackCertificate(t)
	ca := newTestClientCA(t, "spiffe://flashlight.test/issuers/contract-clients")
	baseURL, _ := startMTLSServer(t, map[string]string{
		"FLASHLIGHT_DATA_DIR":                       database,
		"FLASHLIGHT_TLS_CERT_FILE":                  cert,
		"FLASHLIGHT_TLS_KEY_FILE":                   key,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":             writeClientCAFile(t, ca.pem),
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS":       fmt.Sprintf(`[%q]`, testDocumentClientURI),
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":        fmt.Sprintf(`[%q]`, testMetricsClientURI),
		"FLASHLIGHT_ADMIN_DIR":                      t.TempDir(),
		"FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS":   fmt.Sprintf(`[%q]`, readerURI),
		"FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS": fmt.Sprintf(`[%q]`, operatorURI),
	})
	now := time.Now()
	clientFor := func(uri string) *http.Client {
		return newMTLSHTTPClient(t, roots, ca.issue(t, uri, now.Add(-time.Minute), now.Add(time.Hour)))
	}
	document := clientFor(testDocumentClientURI)
	waitForMTLSReady(t, document, baseURL)
	roles := []struct {
		name   string
		client *http.Client
	}{
		{name: "document", client: document},
		{name: "metrics", client: clientFor(testMetricsClientURI)},
		{name: "reader", client: clientFor(readerURI)},
		{name: "operator", client: clientFor(operatorURI)},
	}
	services := []struct {
		descriptor protoreflect.ServiceDescriptor
		document   bool
		methods    map[protoreflect.Name]rpcExpectation
	}{
		{
			descriptor: flashlightv1.File_flashlight_v1_document_proto.Services().ByName("DocumentService"),
			document:   true,
			methods: map[protoreflect.Name]rpcExpectation{
				"Get":      {status: http.StatusBadRequest, code: "invalid_argument"},
				"BatchGet": {status: http.StatusOK},
				"List":     {status: http.StatusBadRequest, code: "invalid_argument"},
				"Query":    {status: http.StatusBadRequest, code: "invalid_argument"},
				"Apply":    {status: http.StatusBadRequest, code: "invalid_argument"},
			},
		},
		{
			descriptor: adminv1.File_flashlight_admin_v1_admin_proto.Services().ByName("AdminService"),
			methods: map[protoreflect.Name]rpcExpectation{
				"GetServerStatus":         {status: http.StatusOK, reader: true},
				"ListIndexes":             {status: http.StatusOK, reader: true},
				"StartIndexCreation":      {status: http.StatusBadRequest, code: "invalid_argument"},
				"StartIndexRebuild":       {status: http.StatusBadRequest, code: "invalid_argument"},
				"StartIndexDrop":          {status: http.StatusBadRequest, code: "invalid_argument"},
				"StartBackup":             {status: http.StatusBadRequest, code: "invalid_argument"},
				"StartBackupVerification": {status: http.StatusBadRequest, code: "invalid_argument"},
				"ListBackups":             {status: http.StatusOK, reader: true},
				"StartCompaction":         {status: http.StatusBadRequest, code: "invalid_argument"},
				"GetOperation":            {status: http.StatusBadRequest, code: "invalid_argument", reader: true},
				"ListOperations":          {status: http.StatusOK, reader: true},
			},
		},
	}
	wires := []struct {
		name        string
		contentType string
		marshal     func(proto.Message) ([]byte, error)
		unmarshal   func([]byte, proto.Message) error
	}{
		{name: "binary", contentType: "application/proto", marshal: proto.Marshal, unmarshal: proto.Unmarshal},
		{name: "json", contentType: "application/json", marshal: protojson.Marshal, unmarshal: protojson.Unmarshal},
	}
	for _, service := range services {
		methods := service.descriptor.Methods()
		if methods.Len() != len(service.methods) {
			t.Fatalf("%s has %d methods but %d contract cases", service.descriptor.FullName(), methods.Len(), len(service.methods))
		}
		for i := range methods.Len() {
			method := methods.Get(i)
			expectation, exists := service.methods[method.Name()]
			if !exists {
				t.Fatalf("missing contract case for %s", method.FullName())
			}
			endpoint := baseURL + "/" + string(service.descriptor.FullName()) + "/" + string(method.Name())
			for _, wire := range wires {
				payload, err := wire.marshal(dynamicpb.NewMessage(method.Input()))
				if err != nil {
					t.Fatal(err)
				}
				for _, role := range roles {
					t.Run(string(method.Name())+"/"+wire.name+"/"+role.name, func(t *testing.T) {
						allowed := service.document && role.name == "document" ||
							!service.document && (role.name == "operator" || role.name == "reader" && expectation.reader)
						want := expectation
						if !allowed {
							want = rpcExpectation{status: http.StatusForbidden, code: "permission_denied"}
						}
						body := assertRPCResponse(t, role.client, endpoint, wire.contentType, payload, want)
						if want.code == "" {
							if err := wire.unmarshal(body, dynamicpb.NewMessage(method.Output())); err != nil {
								t.Fatalf("decode successful response: %v", err)
							}
						}
					})
				}
			}
		}
	}
}

func assertRPCResponse(t *testing.T, client *http.Client, endpoint, contentType string, payload []byte, want rpcExpectation) []byte {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Connect-Protocol-Version", "1")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != want.status {
		t.Fatalf("HTTP status %d, want %d, body %q", response.StatusCode, want.status, body)
	}
	if want.code != "" {
		var rpcError struct{ Code string }
		if err := json.Unmarshal(body, &rpcError); err != nil || rpcError.Code != want.code {
			t.Fatalf("Connect error %q, want %s, decode error %v", body, want.code, err)
		}
	}
	return body
}
