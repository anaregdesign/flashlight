package sdk_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/proto"
)

func TestListOverConnect(t *testing.T) {
	const collection = "items"
	const pageSize uint32 = 2
	const nextPageToken = "opaque-next-page"
	const rejectedToken = "invalid"
	const rejectedMessage = "invalid page token"
	firstPage := &flashlightv1.ListResponse{
		Documents: []*flashlightv1.Document{{
			Key:      &flashlightv1.DocumentKey{Collection: collection, Id: "a"},
			JsonBody: []byte(`{"active":true}`),
			Revision: []byte("0123456789abcdef"),
		}},
		NextPageToken: nextPageToken,
	}
	lastPage := &flashlightv1.ListResponse{
		Documents: []*flashlightv1.Document{{
			Key:      &flashlightv1.DocumentKey{Collection: collection, Id: "b"},
			JsonBody: []byte(`{"active":false}`),
			Revision: []byte("fedcba9876543210"),
		}},
	}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(listServer{
		list: func(request *flashlightv1.ListRequest) (*connect.Response[flashlightv1.ListResponse], error) {
			switch {
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection}):
				return connect.NewResponse(firstPage), nil
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection, PageSize: pageSize, PageToken: nextPageToken}):
				return connect.NewResponse(lastPage), nil
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection, PageSize: pageSize, PageToken: rejectedToken}):
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New(rejectedMessage))
			default:
				t.Errorf("unexpected List request %v", request)
				return nil, connect.NewError(connect.CodeInternal, nil)
			}
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)

	page, err := client.List(t.Context(), collection, 0, "")
	if err != nil || !proto.Equal(page, firstPage) {
		t.Fatalf("first List page = %v, %v, want %v", page, err, firstPage)
	}
	page, err = client.List(t.Context(), collection, pageSize, page.GetNextPageToken())
	if err != nil || !proto.Equal(page, lastPage) {
		t.Fatalf("last List page = %v, %v, want %v", page, err, lastPage)
	}
	page, err = client.List(t.Context(), collection, pageSize, rejectedToken)
	var rpcError *connect.Error
	if page != nil || !errors.As(err, &rpcError) || rpcError.Code() != connect.CodeInvalidArgument || rpcError.Message() != rejectedMessage {
		t.Fatalf("List with a rejected token = %v, %v, want nil and invalid argument", page, err)
	}
}

type listServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	list func(*flashlightv1.ListRequest) (*connect.Response[flashlightv1.ListResponse], error)
}

func (s listServer) List(_ context.Context, request *connect.Request[flashlightv1.ListRequest]) (*connect.Response[flashlightv1.ListResponse], error) {
	return s.list(request.Msg)
}
