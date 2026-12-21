package connectapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"
	"google.golang.org/protobuf/proto"
)

func TestDocumentGzipNegotiation(t *testing.T) {
	store := newTestStore(t)
	key := &pb.DocumentKey{Collection: "orders", Id: "small-get"}
	client := testClient(store)
	apply(t, client, putIfAbsent(key, `{"status":"paid"}`))
	request := &pb.GetRequest{Namespace: "test", Key: key}
	want, err := client.Get(t.Context(), connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	_, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", store)})
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)

	for _, protocol := range []struct {
		name     string
		option   connect.ClientOption
		encoding string
		accept   string
	}{
		{name: "Connect", encoding: "Content-Encoding", accept: "Accept-Encoding"},
		{name: "gRPC", option: connect.WithGRPC(), encoding: "Grpc-Encoding", accept: "Grpc-Accept-Encoding"},
		{name: "gRPC-Web", option: connect.WithGRPCWeb(), encoding: "Grpc-Encoding", accept: "Grpc-Accept-Encoding"},
	} {
		t.Run(protocol.name, func(t *testing.T) {
			for _, mode := range []struct {
				name         string
				option       connect.ClientOption
				requestGzip  string
				responseGzip string
			}{
				{name: "receive gzip", responseGzip: "gzip"},
				{name: "send gzip", option: connect.WithSendGzip(), requestGzip: "gzip", responseGzip: "gzip"},
				{name: "identity", option: connect.WithAcceptCompression("gzip", nil, nil)},
			} {
				t.Run(mode.name, func(t *testing.T) {
					var options []connect.ClientOption
					if protocol.option != nil {
						options = append(options, protocol.option)
					}
					if mode.option != nil {
						options = append(options, mode.option)
					}
					transport := &compressionHeaders{transport: server.Client().Transport}
					client := pbconnect.NewDocumentServiceClient(&http.Client{Transport: transport}, server.URL, options...)
					got, err := client.Get(t.Context(), connect.NewRequest(request))
					if err != nil {
						t.Fatal(err)
					}
					if !proto.Equal(got.Msg, want.Msg) {
						t.Fatalf("Get returned %v, want %v", got.Msg, want.Msg)
					}
					if got := transport.request.Get(protocol.encoding); got != mode.requestGzip {
						t.Errorf("request %s = %q, want %q", protocol.encoding, got, mode.requestGzip)
					}
					if got := transport.response.Get(protocol.encoding); got != mode.responseGzip {
						t.Errorf("response %s = %q, want %q", protocol.encoding, got, mode.responseGzip)
					}
					if protocol.option != nil {
						if got := transport.response.Get(protocol.accept); got != "gzip" {
							t.Errorf("response %s = %q, want gzip advertised once", protocol.accept, got)
						}
					}
				})
			}
		})
	}
}

type compressionHeaders struct {
	transport http.RoundTripper
	request   http.Header
	response  http.Header
}

func (c *compressionHeaders) RoundTrip(request *http.Request) (*http.Response, error) {
	c.request = request.Header.Clone()
	response, err := c.transport.RoundTrip(request)
	if err == nil {
		c.response = response.Header.Clone()
	}
	return response, err
}
