package sdk_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/proto"
)

func TestQueryOverConnect(t *testing.T) {
	request := &pb.QueryRequest{
		Collection: "orders", Index: "by_status_and_date", PageSize: 1, PageToken: "page-one",
		EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "pending"}}},
		NextRange:   &pb.Range{Lower: &pb.Scalar{Value: &pb.Scalar_Int64Value{Int64Value: 9007199254740993}}},
	}
	want := &pb.QueryResponse{
		Documents:     []*pb.Document{{Key: &pb.DocumentKey{Collection: "orders", Id: "order-two"}, JsonBody: []byte(`{}`), Revision: []byte("0123456789abcdef")}},
		NextPageToken: "page-two",
	}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(queryServer{
		query: func(got *pb.QueryRequest) (*connect.Response[pb.QueryResponse], error) {
			if !proto.Equal(got, request) {
				t.Errorf("Query sent %v, want %v", got, request)
			}
			return connect.NewResponse(want), nil
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)
	page, err := client.Query(t.Context(), request)
	if err != nil || !proto.Equal(page, want) {
		t.Fatalf("Query = %v, %v, want %v", page, err, want)
	}
}

type queryServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	query func(*pb.QueryRequest) (*connect.Response[pb.QueryResponse], error)
}

func (s queryServer) Query(_ context.Context, request *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	return s.query(request.Msg)
}
