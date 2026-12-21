package connectapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/documenttest"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestDocumentMasksAndBatchGet(t *testing.T) {
	for _, wire := range []struct {
		name string
		opts []connect.ClientOption
	}{
		{name: "binary"},
		{name: "ProtoJSON", opts: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(wire.name, func(t *testing.T) {
			long := strings.Repeat("!", document.MaxFieldPathBytes)
			store := newTestStore(t, document.IndexDefinition{
				Collection: "orders", Name: "by_long",
				Fields: []document.IndexField{{Path: []string{long}, Type: document.StringField}},
			})
			client := testClient(store, wire.opts...)
			ctx := t.Context()
			key := &pb.DocumentKey{Collection: "orders", Id: "a"}
			missing := &pb.DocumentKey{Collection: "orders", Id: "missing"}
			body := fmt.Sprintf(`{"status":"ready","contact":{"city":"Osaka","zip":"123"},"literal.key":true,"__name__":"literal",%q:"long"}`, long)
			created := apply(t, client, putIfAbsent(key, body))
			wantedFields := fmt.Sprintf(`{"contact":{"city":"Osaka"},"literal.key":true,"__name__":"literal",%q:"long"}`, long)
			mask := fieldMask([]string{"contact", "city"}, []string{"literal.key"}, []string{"__name__"}, []string{long})
			for _, read := range []struct {
				name     string
				document func(*pb.DocumentMask) *pb.Document
			}{
				{"Get", func(mask *pb.DocumentMask) *pb.Document {
					got, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key, Mask: mask}))
					if err != nil {
						t.Fatal(err)
					}
					return got.Msg.GetDocument()
				}},
				{"BatchGet", func(mask *pb.DocumentMask) *pb.Document {
					batch, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Namespace: "test", Keys: []*pb.DocumentKey{missing, key}, Mask: mask}))
					if err != nil {
						t.Fatal(err)
					}
					results := batch.Msg.GetResults()
					if len(results) != 2 || !proto.Equal(results[0].GetMissing(), missing) {
						t.Fatalf("batch results: %v", results)
					}
					return results[1].GetFound()
				}},
				{"List", func(mask *pb.DocumentMask) *pb.Document {
					page, err := client.List(ctx, connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: "orders", Mask: mask}))
					if err != nil || len(page.Msg.GetDocuments()) != 1 {
						t.Fatalf("list results: %v, %v", page, err)
					}
					return page.Msg.GetDocuments()[0]
				}},
				{"Query", func(mask *pb.DocumentMask) *pb.Document {
					matched := readQuery(t, client, &pb.QueryRequest{Namespace: "test",
						Collection: "orders", Index: "by_long", Mask: mask,
						EqualPrefix: []*pb.Scalar{stringOperand("long")},
					}).GetDocuments()
					if len(matched) != 1 {
						t.Fatalf("query results: %v", matched)
					}
					return matched[0]
				}},
			} {
				for _, test := range []struct {
					name string
					mask *pb.DocumentMask
					want string
				}{
					{"all fields", nil, body},
					{"metadata only", &pb.DocumentMask{}, "{}"},
					{"selected fields", mask, wantedFields},
				} {
					got := read.document(test.mask)
					if !proto.Equal(documenttest.Fields(got), documenttest.Object(test.want)) ||
						!proto.Equal(got.GetKey(), key) ||
						!proto.Equal(got.GetCreateTime(), created) ||
						!proto.Equal(got.GetUpdateTime(), created) {
						t.Errorf("%s, %s: document = %v", read.name, test.name, got)
					}
				}
			}

			patch := putIfUpdateTimeMatches(key, created, `{"contact":{"city":"Kyoto"},"__name__":"patched","ignored":true}`)
			patch.GetPut().UpdateMask = mask
			updated := apply(t, client, patch)
			got, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
			if err != nil || !proto.Equal(documenttest.Fields(got.Msg.GetDocument()), documenttest.Object(
				`{"status":"ready","contact":{"city":"Kyoto","zip":"123"},"__name__":"patched"}`)) ||
				!proto.Equal(got.Msg.GetDocument().GetCreateTime(), created) || !proto.Equal(got.Msg.GetDocument().GetUpdateTime(), updated) {
				t.Fatalf("masked update: %v, %v", got, err)
			}
			emptyPatch := putIfUpdateTimeMatches(key, updated, `{"contact":null}`)
			emptyPatch.GetPut().UpdateMask = &pb.DocumentMask{}
			advanced := apply(t, client, emptyPatch)
			preserved, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
			if err != nil || !proto.Equal(documenttest.Fields(preserved.Msg.GetDocument()), documenttest.Fields(got.Msg.GetDocument())) ||
				!proto.Equal(preserved.Msg.GetDocument().GetCreateTime(), created) ||
				!proto.Equal(preserved.Msg.GetDocument().GetUpdateTime(), advanced) || proto.Equal(advanced, updated) {
				t.Fatalf("empty update mask did not preserve fields and advance update time: %v, %v", preserved, err)
			}
		})
	}
}

func TestBinaryApplyRejectsUnknownDeleteField(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &pb.DocumentKey{Collection: "items", Id: "a"}
	apply(t, client, putIfAbsent(key, `{"retained":true}`))

	deleteDoc := &pb.Delete{}
	unknown := protowire.AppendTag(nil, 100, protowire.VarintType)
	unknown = protowire.AppendVarint(unknown, 1)
	deleteDoc.ProtoReflect().SetUnknown(unknown)
	_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{
		{Key: key, Change: &pb.Operation_Delete{Delete: deleteDoc}},
	}}))
	requireCode(t, err, connect.CodeInvalidArgument)
	got, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
	if err != nil || !got.Msg.GetDocument().GetFields()["retained"].GetBooleanValue() {
		t.Fatalf("invalid delete changed the document: %v, %v", got, err)
	}
}

func TestProtoJSONApplyRejectsUnknownDeleteField(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	key := &pb.DocumentKey{Collection: "items", Id: "a"}
	apply(t, client, putIfAbsent(key, `{"retained":true}`))

	_, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", store)})
	for _, contentType := range []string{"application/json", "application/json; charset=utf-8"} {
		body := `{"namespace":"test","batch":[{"key":{"collection":"items","id":"a"},"delete":{"unexpectedField":true}}]}`
		req := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Connect-Protocol-Version", "1")
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		if result.Code != http.StatusBadRequest || !strings.Contains(result.Body.String(), `"code":"invalid_argument"`) {
			t.Fatalf("%s accepted an unknown field: %d %s", contentType, result.Code, result.Body)
		}
	}
	got, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
	if err != nil || !got.Msg.GetDocument().GetFields()["retained"].GetBooleanValue() {
		t.Fatalf("invalid delete changed the document: %v, %v", got, err)
	}
}

func TestApplyRejectsUnknownFieldInUpdateMaskAtomically(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	first := &pb.DocumentKey{Collection: "items", Id: "a"}
	second := &pb.DocumentKey{Collection: "items", Id: "b"}
	original := `{"retained":true}`
	updateTime := apply(t, client, putIfAbsent(first, original), putIfAbsent(second, original))
	for _, test := range []struct {
		name  string
		apply func(*testing.T)
	}{
		{"binary", func(t *testing.T) {
			unknown := protowire.AppendTag(nil, 100, protowire.VarintType)
			unknown = protowire.AppendVarint(unknown, 1)
			patch := putIfUpdateTimeMatches(second, updateTime, "{}")
			patch.GetPut().UpdateMask = &pb.DocumentMask{}
			patch.GetPut().UpdateMask.ProtoReflect().SetUnknown(unknown)
			_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{
				putIfUpdateTimeMatches(first, updateTime, "{}"), patch,
			}}))
			requireCode(t, err, connect.CodeInvalidArgument)
		}},
		{"ProtoJSON", func(t *testing.T) {
			_, handler := connectapi.NewHandler(connectapi.Registry{"test": document.NewService("test", store)})
			body := `{"namespace":"test","batch":[{"key":{"collection":"items","id":"a"},"put":{"body":{}}},{"key":{"collection":"items","id":"b"},"put":{"body":{},"updateMask":{"unexpectedField":true}}}]}`
			request := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Connect-Protocol-Version", "1")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_argument"`) {
				t.Fatalf("unknown mask field returned HTTP %d: %s", response.Code, response.Body)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.apply(t)
			for _, key := range []*pb.DocumentKey{first, second} {
				got, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key}))
				if err != nil || !proto.Equal(documenttest.Fields(got.Msg.GetDocument()), documenttest.Object(original)) ||
					!proto.Equal(got.Msg.GetDocument().GetUpdateTime(), updateTime) {
					t.Fatalf("invalid batch changed %v: %v, %v", key, got, err)
				}
			}
		})
	}
}

func TestBinaryReadRejectsUnknownMaskFields(t *testing.T) {
	client := testClient(newTestStore(t))
	key := &pb.DocumentKey{Collection: "items", Id: "a"}
	apply(t, client, putIfAbsent(key, `{"retained":true}`))
	for _, test := range []struct {
		name    string
		message func(*pb.DocumentMask) proto.Message
	}{
		{"mask", func(mask *pb.DocumentMask) proto.Message { return mask }},
		{"field path", func(mask *pb.DocumentMask) proto.Message { return mask.FieldPaths[0] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			mask := fieldMask([]string{"retained"})
			unknown := protowire.AppendVarint(protowire.AppendTag(nil, 100, protowire.VarintType), 1)
			test.message(mask).ProtoReflect().SetUnknown(unknown)
			_, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: key, Mask: mask}))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
}

func fieldMask(paths ...[]string) *pb.DocumentMask {
	mask := &pb.DocumentMask{FieldPaths: make([]*pb.FieldPath, len(paths))}
	for i, segments := range paths {
		mask.FieldPaths[i] = &pb.FieldPath{Segments: segments}
	}
	return mask
}
