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
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestListOverConnect(t *testing.T) {
	const collection = "items"
	const pageSize uint32 = 2
	const nextPageToken = "opaque-next-page"
	const rejectedToken = "invalid"
	const rejectedMessage = "invalid page token"
	mask := sdk.DocumentMask{"settings.`theme.name`"}
	wireMask := &flashlightv1.DocumentMask{FieldPaths: []*flashlightv1.FieldPath{{Segments: []string{"settings", "theme.name"}}}}
	firstPage := &flashlightv1.ListResponse{
		Documents: []*flashlightv1.Document{{
			Key:        &flashlightv1.DocumentKey{Collection: collection, Id: "a"},
			Fields:     activeBody(true).GetFields(),
			CreateTime: timestamppb.New(testTime(0)),
			UpdateTime: timestamppb.New(testTime(1)),
		}},
		NextPageToken: nextPageToken,
	}
	lastPage := &flashlightv1.ListResponse{
		Documents: []*flashlightv1.Document{{
			Key:        &flashlightv1.DocumentKey{Collection: collection, Id: "b"},
			Fields:     activeBody(false).GetFields(),
			CreateTime: timestamppb.New(testTime(2)),
			UpdateTime: timestamppb.New(testTime(2)),
		}},
	}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(listServer{
		list: func(request *flashlightv1.ListRequest) (*connect.Response[flashlightv1.ListResponse], error) {
			switch {
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection}):
				return connect.NewResponse(firstPage), nil
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection, PageSize: pageSize, PageToken: nextPageToken, Mask: &flashlightv1.DocumentMask{}}):
				return connect.NewResponse(lastPage), nil
			case proto.Equal(request, &flashlightv1.ListRequest{Collection: collection, PageSize: pageSize, PageToken: rejectedToken, Mask: wireMask}):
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
	if err != nil || !matchesPage(page, firstPage) {
		t.Fatalf("first List page = %v, %v, want %v", page, err, firstPage)
	}
	page, err = client.List(t.Context(), collection, pageSize, page.NextPageToken, sdk.DocumentMask{})
	if err != nil || !matchesPage(page, lastPage) {
		t.Fatalf("last List page = %v, %v, want %v", page, err, lastPage)
	}
	page, err = client.List(t.Context(), collection, pageSize, rejectedToken, mask)
	var rpcError *connect.Error
	if len(page.Documents) != 0 || !errors.As(err, &rpcError) || rpcError.Code() != connect.CodeInvalidArgument || rpcError.Message() != rejectedMessage {
		t.Fatalf("List with a rejected token = %v, %v, want an empty page and invalid argument", page, err)
	}
}

type listServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	list func(*flashlightv1.ListRequest) (*connect.Response[flashlightv1.ListResponse], error)
}

func (s listServer) List(_ context.Context, request *connect.Request[flashlightv1.ListRequest]) (*connect.Response[flashlightv1.ListResponse], error) {
	return s.list(request.Msg)
}

func matchesPage(page sdk.Page, want *flashlightv1.ListResponse) bool {
	if page.NextPageToken != want.GetNextPageToken() || len(page.Documents) != len(want.GetDocuments()) {
		return false
	}
	for i, doc := range page.Documents {
		wire := want.GetDocuments()[i]
		if !doc.CreateTime.Equal(wire.GetCreateTime().AsTime()) || !doc.UpdateTime.Equal(wire.GetUpdateTime().AsTime()) ||
			doc.Key.Collection != sdk.Collection(wire.GetKey().GetCollection()) ||
			doc.Key.ID != sdk.ID(wire.GetKey().GetId()) ||
			!proto.Equal(&flashlightv1.MapValue{Fields: doc.Fields}, &flashlightv1.MapValue{Fields: wire.GetFields()}) {
			return false
		}
	}
	return true
}
