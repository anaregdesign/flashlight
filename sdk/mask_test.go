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

func TestGetAndBatchGetPassMasksAndPreserveResultOrder(t *testing.T) {
	found := sdk.Key{Collection: "items", ID: "b"}
	missing := sdk.Key{Collection: "other", ID: "a"}
	foundKey := &pb.DocumentKey{Collection: "items", Id: "b"}
	missingKey := &pb.DocumentKey{Collection: "other", Id: "a"}
	mask := sdk.DocumentMask{{"active"}, {"settings", "theme"}, {"settings.theme"}}
	wireMask := &pb.DocumentMask{FieldPaths: []*pb.FieldPath{
		{Segments: []string{"active"}}, {Segments: []string{"settings", "theme"}}, {Segments: []string{"settings.theme"}},
	}}
	doc := &pb.Document{
		Key: foundKey, Fields: activeBody(true).GetFields(),
		CreateTime: timestamppb.New(testTime(0)), UpdateTime: timestamppb.New(testTime(1)),
	}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(projectedServer{
		get: func(req *pb.GetRequest) *pb.GetResponse {
			want := &pb.GetRequest{Key: foundKey, Mask: wireMask}
			if !proto.Equal(req, want) {
				t.Errorf("Get = %v, want %v", req, want)
			}
			return &pb.GetResponse{Document: doc}
		},
		batchGet: func(req *pb.BatchGetRequest) *pb.BatchGetResponse {
			want := &pb.BatchGetRequest{Keys: []*pb.DocumentKey{foundKey, missingKey, foundKey}, Mask: wireMask}
			if !proto.Equal(req, want) {
				t.Errorf("BatchGet = %v, want %v", req, want)
			}
			return &pb.BatchGetResponse{Results: []*pb.BatchGetResult{
				{Result: &pb.BatchGetResult_Found{Found: doc}},
				{Result: &pb.BatchGetResult_Missing{Missing: missingKey}},
				{Result: &pb.BatchGetResult_Found{Found: doc}},
			}}
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)

	got, err := client.Get(t.Context(), found, mask)
	if err != nil || got.Key != found || !got.Fields["active"].GetBooleanValue() || !got.CreateTime.Equal(testTime(0)) ||
		!got.UpdateTime.Equal(testTime(1)) {
		t.Fatalf("projected Get = %v, %v", got, err)
	}
	keys := []sdk.Key{found, missing, found}
	results, err := client.BatchGet(t.Context(), keys, mask)
	if err != nil || len(results) != len(keys) {
		t.Fatalf("BatchGet = %v, %v", results, err)
	}
	for i, result := range results {
		if result.Key != keys[i] || (result.Document == nil) != (result.Key == missing) {
			t.Fatalf("batch result %d lost its requested key or found state: %v", i, result)
		}
		if result.Document != nil && (result.Document.Key != result.Key ||
			!result.Document.Fields["active"].GetBooleanValue()) {
			t.Fatalf("wrong projected body for batch result %d: %v", i, result.Document)
		}
	}
	_, err = client.Get(t.Context(), found, mask, mask)
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("Get with duplicate masks returned %v, want invalid argument", err)
	}
}

func TestApplySendsPatchMaskAndOptionalPreconditions(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "update"}
	typedKey := sdk.Key{Collection: "items", ID: "measurement"}
	deleteKey := sdk.Key{Collection: "items", ID: "delete"}
	checkKey := sdk.Key{Collection: "other", ID: "absent"}
	body := activeBody(false)
	reading := &pb.MapValue{Fields: map[string]*pb.Value{
		"reading": {Kind: &pb.Value_DoubleValue{DoubleValue: 30.5}},
	}}
	mask := sdk.DocumentMask{{"active"}, {"retired"}}
	want := &pb.ApplyRequest{Batch: []*pb.Operation{
		{
			Key:             &pb.DocumentKey{Collection: "items", Id: "update"},
			CurrentDocument: wireExists(true),
			Change: &pb.Operation_Put{Put: &pb.Put{
				Body: body, UpdateMask: &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"active"}}, {Segments: []string{"retired"}}}},
			}},
		},
		{
			Key: &pb.DocumentKey{Collection: "items", Id: "measurement"},
			Change: &pb.Operation_Put{Put: &pb.Put{
				Body: reading, UpdateMask: &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"reading"}}}},
			}},
		},
		{Key: &pb.DocumentKey{Collection: "items", Id: "delete"}, Change: &pb.Operation_Delete{Delete: &pb.Delete{}}},
		{
			Key:             &pb.DocumentKey{Collection: "other", Id: "absent"},
			CurrentDocument: wireExists(false),
			Change:          &pb.Operation_Check{Check: &pb.Check{}},
		},
	}}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(applyServer{
		apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
			if !proto.Equal(req, want) {
				t.Errorf("Apply = %v, want %v", req, want)
			}
			return &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(1))}, nil
		},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := sdk.NewClient(server.Client(), server.URL)
	patch, err := sdk.PatchOperation(key, `{"active":false}`, mask, sdk.Exists(true))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := client.Apply(t.Context(),
		patch,
		sdk.TypedPatchOperation(typedKey, reading, sdk.DocumentMask{{"reading"}}, nil),
		sdk.DeleteOperation(deleteKey, nil),
		sdk.CheckOperation(checkKey, sdk.Exists(false)),
	)
	if err != nil || updated == nil || !updated.Equal(testTime(1)) {
		t.Fatalf("Apply = %v, %v", updated, err)
	}
}

func TestClientPatchPreservesPreciseNestedJSON(t *testing.T) {
	key := sdk.Key{Collection: "items", ID: "numbers"}
	const bodyJSON = `{"settings":{"numbers":[9007199254740993,18446744073709551615,0.123456789012345678901,null,true]}}`
	body := &pb.MapValue{Fields: map[string]*pb.Value{
		"settings": {Kind: &pb.Value_MapValue{MapValue: &pb.MapValue{Fields: map[string]*pb.Value{
			"numbers": {Kind: &pb.Value_ArrayValue{ArrayValue: &pb.ArrayValue{Values: []*pb.Value{
				{Kind: &pb.Value_IntegerValue{IntegerValue: 9007199254740993}},
				{Kind: &pb.Value_UnsignedIntegerValue{UnsignedIntegerValue: 18446744073709551615}},
				{Kind: &pb.Value_DecimalValue{DecimalValue: "0.123456789012345678901"}},
				{Kind: &pb.Value_NullValue{NullValue: pb.NullValue_NULL_VALUE_NULL}},
				{Kind: &pb.Value_BooleanValue{BooleanValue: true}},
			}}}},
		}}}},
	}}
	for _, test := range []struct {
		name      string
		mask      sdk.DocumentMask
		fieldPath []*pb.FieldPath
	}{
		{name: "nested field", mask: sdk.DocumentMask{{"settings", "numbers"}}, fieldPath: []*pb.FieldPath{{Segments: []string{"settings", "numbers"}}}},
		{name: "nil mask"},
		{name: "empty mask", mask: sdk.DocumentMask{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := &pb.ApplyRequest{Batch: []*pb.Operation{{
				Key:             &pb.DocumentKey{Collection: "items", Id: "numbers"},
				CurrentDocument: wireUpdatedAt(testTime(1)),
				Change: &pb.Operation_Put{Put: &pb.Put{
					Body:       body,
					UpdateMask: &pb.DocumentMask{FieldPaths: test.fieldPath},
				}},
			}}}
			_, handler := flashlightv1connect.NewDocumentServiceHandler(applyServer{
				apply: func(req *pb.ApplyRequest) (*pb.ApplyResponse, error) {
					if !proto.Equal(req, want) {
						t.Errorf("Apply = %v, want %v", req, want)
					}
					return &pb.ApplyResponse{UpdateTime: timestamppb.New(testTime(2))}, nil
				},
			})
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := sdk.NewClient(server.Client(), server.URL)
			updated, err := client.Patch(t.Context(), key, bodyJSON, test.mask, sdk.UpdatedAt(testTime(1)))
			if err != nil || !updated.Equal(testTime(2)) {
				t.Fatalf("Patch = %v, %v, want %v", updated, err, testTime(2))
			}
		})
	}
}

type projectedServer struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	get      func(*pb.GetRequest) *pb.GetResponse
	batchGet func(*pb.BatchGetRequest) *pb.BatchGetResponse
}

func (s projectedServer) Get(_ context.Context, req *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error) {
	return connect.NewResponse(s.get(req.Msg)), nil
}

func (s projectedServer) BatchGet(_ context.Context, req *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error) {
	return connect.NewResponse(s.batchGet(req.Msg)), nil
}
