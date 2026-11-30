package connectapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/documenttest"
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
			store := newTestStore(t)
			client := testClient(store, wire.opts...)
			ctx := t.Context()
			key := &pb.DocumentKey{Collection: "orders", Id: "a"}
			missing := &pb.DocumentKey{Collection: "orders", Id: "missing"}
			created := apply(t, client, putIfAbsent(key, `{"status":"ready","contact":{"city":"Osaka","zip":"123"},"literal.key":true}`))[0]
			mask := &pb.DocumentMask{FieldPaths: []string{"contact.city", "`literal.key`"}}
			want := documenttest.Object(`{"contact":{"city":"Osaka"},"literal.key":true}`)

			got, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: key, Mask: mask}))
			if err != nil || !proto.Equal(documenttest.Fields(got.Msg.GetDocument()), want) ||
				!proto.Equal(got.Msg.GetDocument().GetCreateTime(), created) || !proto.Equal(got.Msg.GetDocument().GetUpdateTime(), created) {
				t.Fatalf("projected Get: %v, %v", got, err)
			}
			page, err := client.List(ctx, connect.NewRequest(&pb.ListRequest{Collection: "orders", Mask: &pb.DocumentMask{}}))
			if err != nil || len(page.Msg.GetDocuments()) != 1 || len(page.Msg.GetDocuments()[0].GetFields()) != 0 ||
				!proto.Equal(page.Msg.GetDocuments()[0].GetUpdateTime(), created) {
				t.Fatalf("metadata-only List: %v, %v", page, err)
			}
			batch, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Keys: []*pb.DocumentKey{missing, key}, Mask: mask}))
			if err != nil {
				t.Fatal(err)
			}
			results := batch.Msg.GetResults()
			if len(results) != 2 || !proto.Equal(results[0].GetMissing(), missing) || !proto.Equal(documenttest.Fields(results[1].GetFound()), want) {
				t.Fatalf("projected BatchGet: %v", results)
			}

			if err := store.CreateIndex(ctx, document.IndexDefinition{
				Collection: "orders", Name: "by_status",
				Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}},
			}); err != nil {
				t.Fatal(err)
			}
			query := &pb.QueryRequest{
				Collection: "orders", Index: "by_status",
				EqualPrefix: []*pb.Scalar{stringOperand("ready")},
				Select:      &pb.DocumentMask{FieldPaths: []string{"__name__"}},
			}
			matched := readQuery(t, client, query).GetDocuments()
			if len(matched) != 1 || !proto.Equal(matched[0].GetKey(), key) || len(matched[0].GetFields()) != 0 {
				t.Fatalf("metadata-only Query: %v", matched)
			}
			query.Select = &pb.DocumentMask{}
			matched = readQuery(t, client, query).GetDocuments()
			if len(matched) != 1 || len(matched[0].GetFields()) != 3 {
				t.Fatalf("empty select must include all fields: %v", matched)
			}

			patch := putIfUpdateTimeMatches(key, created, `{"contact":{"city":"Kyoto"},"ignored":true}`)
			patch.GetPut().UpdateMask = &pb.DocumentMask{FieldPaths: []string{"contact.city", "`literal.key`"}}
			updated := apply(t, client, patch)[0]
			got, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: key}))
			if err != nil || !proto.Equal(documenttest.Fields(got.Msg.GetDocument()), documenttest.Object(
				`{"status":"ready","contact":{"city":"Kyoto","zip":"123"}}`)) ||
				!proto.Equal(got.Msg.GetDocument().GetCreateTime(), created) || !proto.Equal(got.Msg.GetDocument().GetUpdateTime(), updated) {
				t.Fatalf("masked update: %v, %v", got, err)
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
	_, err := client.Apply(t.Context(), connect.NewRequest(&pb.ApplyRequest{Operations: []*pb.Operation{
		{Key: key, Change: &pb.Operation_Delete{Delete: deleteDoc}},
	}}))
	requireCode(t, err, connect.CodeInvalidArgument)
	got, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Key: key}))
	if err != nil || !got.Msg.GetDocument().GetFields()["retained"].GetBooleanValue() {
		t.Fatalf("invalid delete changed the document: %v, %v", got, err)
	}
}

func TestProtoJSONApplyRejectsUnknownDeleteField(t *testing.T) {
	store := newTestStore(t)
	client := testClient(store)
	key := &pb.DocumentKey{Collection: "items", Id: "a"}
	apply(t, client, putIfAbsent(key, `{"retained":true}`))

	_, handler := connectapi.NewHandler(document.NewService(store))
	for _, contentType := range []string{"application/json", "application/json; charset=utf-8"} {
		body := `{"operations":[{"key":{"collection":"items","id":"a"},"delete":{"unexpectedField":true}}]}`
		req := httptest.NewRequest(http.MethodPost, flashlightv1connect.DocumentServiceApplyProcedure, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Connect-Protocol-Version", "1")
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		if result.Code != http.StatusBadRequest || !strings.Contains(result.Body.String(), `"code":"invalid_argument"`) {
			t.Fatalf("%s accepted an unknown field: %d %s", contentType, result.Code, result.Body)
		}
	}
	got, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Key: key}))
	if err != nil || !got.Msg.GetDocument().GetFields()["retained"].GetBooleanValue() {
		t.Fatalf("invalid delete changed the document: %v, %v", got, err)
	}
}
