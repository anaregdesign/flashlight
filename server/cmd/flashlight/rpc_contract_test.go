package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

type rpcExpectation struct {
	status int
	code   string
}

func TestRPCContractMutualTLS(t *testing.T) {
	cert, key, roots := writeLoopbackCertificate(t)
	ca := newTestClientCA(t, "spiffe://flashlight.test/issuers/contract-clients")
	baseURL, _ := startMTLSServer(t, map[string]string{
		"FLASHLIGHT_TLS_CERT_FILE":            cert,
		"FLASHLIGHT_TLS_KEY_FILE":             key,
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       writeClientCAFile(t, ca.pem),
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": fmt.Sprintf(`[%q]`, testDocumentClientURI),
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":  fmt.Sprintf(`[%q]`, testMetricsClientURI),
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
	}
	service, err := protoregistry.GlobalFiles.FindDescriptorByName(pbconnect.DocumentServiceName)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, ok := service.(protoreflect.ServiceDescriptor)
	if !ok {
		t.Fatalf("%s is not a service", service.FullName())
	}
	expectations := map[protoreflect.Name]rpcExpectation{
		"Get":          {status: http.StatusBadRequest, code: "invalid_argument"},
		"BatchGet":     {status: http.StatusOK},
		"List":         {status: http.StatusBadRequest, code: "invalid_argument"},
		"Query":        {status: http.StatusBadRequest, code: "invalid_argument"},
		"Apply":        {status: http.StatusBadRequest, code: "invalid_argument"},
		"Count":        {status: http.StatusBadRequest, code: "invalid_argument"},
		"WatchChanges": {status: http.StatusForbidden, code: "permission_denied"},
		"AckChanges":   {status: http.StatusForbidden, code: "permission_denied"},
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
	methods := descriptor.Methods()
	if methods.Len() != len(expectations) {
		t.Fatalf("%s has %d methods but %d contract cases", descriptor.FullName(), methods.Len(), len(expectations))
	}
	for i := range methods.Len() {
		method := methods.Get(i)
		expectation, exists := expectations[method.Name()]
		if !exists {
			t.Fatalf("missing contract case for %s", method.FullName())
		}
		endpoint := baseURL + "/" + string(descriptor.FullName()) + "/" + string(method.Name())
		for _, wire := range wires {
			input := dynamicpb.NewMessage(method.Input())
			input.Set(method.Input().Fields().ByName("namespace"), protoreflect.ValueOfString("test"))
			payload, err := wire.marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			for _, role := range roles {
				t.Run(string(method.Name())+"/"+wire.name+"/"+role.name, func(t *testing.T) {
					want := expectation
					if role.name != "document" {
						want = rpcExpectation{status: http.StatusForbidden, code: "permission_denied"}
					}
					if method.IsStreamingServer() {
						if method.Name() != "WatchChanges" {
							t.Fatalf("unexpected streaming method %s", method.Name())
						}
						var opts []connect.ClientOption
						if wire.name == "json" {
							opts = append(opts, connect.WithProtoJSON())
						}
						client := pbconnect.NewDocumentServiceClient(role.client, baseURL, opts...)
						stream, err := client.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{Namespace: "test", Consumer: "audit"}))
						if err == nil {
							defer stream.Close()
							if stream.Receive() {
								t.Fatal("unauthorized watch returned data")
							}
							err = stream.Err()
						}
						if connect.CodeOf(err).String() != want.code {
							t.Fatalf("watch error %v, want %s", err, want.code)
						}
						return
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
