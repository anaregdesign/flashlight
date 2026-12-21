package sdk_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestQueryOverConnect(t *testing.T) {
	want := &pb.QueryResponse{
		Documents:     []*pb.Document{{Key: &pb.DocumentKey{Collection: "orders", Id: "order-two"}, CreateTime: timestamppb.New(testTime(0)), UpdateTime: timestamppb.New(testTime(1))}},
		NextPageToken: "page-two",
	}
	for _, test := range []struct {
		name          string
		allowEventual bool
		mask          sdk.DocumentMask
		wire          *pb.DocumentMask
		options       []connect.ClientOption
	}{
		{name: "omitted"},
		{name: "asynchronous", allowEventual: true},
		{name: "empty", mask: sdk.DocumentMask{}, wire: &pb.DocumentMask{}, options: []connect.ClientOption{connect.WithProtoJSON()}},
		{
			name: "literal segments",
			mask: sdk.DocumentMask{"customer.name", "`customer.name`", "__name__"},
			wire: &pb.DocumentMask{FieldPaths: []*pb.FieldPath{
				{Segments: []string{"customer", "name"}}, {Segments: []string{"customer.name"}}, {Segments: []string{"__name__"}},
			}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := &pb.QueryRequest{Namespace: "test",
				AllowEventual: test.allowEventual,
				Collection:    "orders", Index: "by_status_and_date", PageSize: 1, PageToken: "page-one", Mask: test.wire,
				EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "pending"}}},
				NextRange:   &pb.Range{Lower: &pb.Scalar{Value: &pb.Scalar_IntegerValue{IntegerValue: 9007199254740993}}},
			}
			_, handler := pbconnect.NewDocumentServiceHandler(queryServer{
				query: func(got *pb.QueryRequest) (*connect.Response[pb.QueryResponse], error) {
					if !proto.Equal(got, request) {
						t.Errorf("Query sent %v, want %v", got, request)
					}
					return connect.NewResponse(want), nil
				},
			})
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := sdk.NewClient(server.Client(), server.URL, test.options...).Namespace("test")
			page, err := client.Query(t.Context(), sdk.Query{
				AllowEventual: test.allowEventual,
				Collection:    "orders", Index: "by_status_and_date", PageSize: 1, PageToken: "page-one",
				EqualPrefix: []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "pending"}}},
				NextRange:   &sdk.Range{Lower: &sdk.Scalar{Value: &sdk.Scalar_IntegerValue{IntegerValue: 9007199254740993}}},
				Mask:        test.mask,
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
	pbconnect.UnimplementedDocumentServiceHandler
	count func(*pb.CountRequest) (*connect.Response[pb.CountResponse], error)
	query func(*pb.QueryRequest) (*connect.Response[pb.QueryResponse], error)
}

func (s queryServer) Query(_ context.Context, request *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	return s.query(request.Msg)
}

func (s queryServer) Count(_ context.Context, request *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error) {
	return s.count(request.Msg)
}

func TestCountOverConnect(t *testing.T) {
	request := &pb.CountRequest{Namespace: "test",
		Collection: "orders", Index: "by_status_and_date",
		Tuple: []*pb.Scalar{
			{Value: &pb.Scalar_StringValue{StringValue: "pending"}},
			{Value: &pb.Scalar_IntegerValue{IntegerValue: 9007199254740993}},
		},
	}
	const want = 1<<63 + 1
	_, handler := pbconnect.NewDocumentServiceHandler(queryServer{
		count: func(got *pb.CountRequest) (*connect.Response[pb.CountResponse], error) {
			if !proto.Equal(got, request) {
				t.Errorf("Count sent %v, want %v", got, request)
			}
			return connect.NewResponse(&pb.CountResponse{Count: want}), nil
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL, connect.WithProtoJSON()).Namespace("test")
	got, err := client.Count(t.Context(), "orders", "by_status_and_date", request.Tuple)
	if err != nil || got != want {
		t.Fatalf("Count = %d, %v, want %d", got, err, uint64(want))
	}
}
