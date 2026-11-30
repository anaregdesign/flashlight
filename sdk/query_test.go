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
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestQueryOverConnect(t *testing.T) {
	want := &pb.QueryResponse{
		Documents:     []*pb.Document{{Key: &pb.DocumentKey{Collection: "orders", Id: "order-two"}, CreateTime: timestamppb.New(testTime(0)), UpdateTime: timestamppb.New(testTime(1))}},
		NextPageToken: "page-two",
	}
	for _, test := range []struct {
		name    string
		mask    sdk.DocumentMask
		wire    *pb.DocumentMask
		options []connect.ClientOption
	}{
		{name: "omitted"},
		{name: "empty", mask: sdk.DocumentMask{}, wire: &pb.DocumentMask{}, options: []connect.ClientOption{connect.WithProtoJSON()}},
		{
			name: "literal segments",
			mask: sdk.DocumentMask{{"customer", "name"}, {"customer.name"}, {"__name__"}},
			wire: &pb.DocumentMask{FieldPaths: []*pb.FieldPath{
				{Segments: []string{"customer", "name"}}, {Segments: []string{"customer.name"}}, {Segments: []string{"__name__"}},
			}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := &pb.QueryRequest{
				Collection: "orders", Index: "by_status_and_date", PageSize: 1, PageToken: "page-one", Mask: test.wire,
				EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "pending"}}},
				NextRange:   &pb.Range{Lower: &pb.Scalar{Value: &pb.Scalar_IntegerValue{IntegerValue: 9007199254740993}}},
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
			client := sdk.NewClient(server.Client(), server.URL, test.options...)
			page, err := client.Query(t.Context(), sdk.Query{
				Collection: "orders", Index: "by_status_and_date", PageSize: 1, PageToken: "page-one",
				EqualPrefix: request.EqualPrefix, NextRange: request.NextRange, Mask: test.mask,
			})
			if err != nil || !matchesPage(page, &pb.ListResponse{
				Documents: want.Documents, NextPageToken: want.NextPageToken,
			}) {
				t.Fatalf("Query = %v, %v, want %v", page, err, want)
			}
		})
	}
}

type queryServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	query func(*pb.QueryRequest) (*connect.Response[pb.QueryResponse], error)
}

func (s queryServer) Query(_ context.Context, request *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	return s.query(request.Msg)
}
