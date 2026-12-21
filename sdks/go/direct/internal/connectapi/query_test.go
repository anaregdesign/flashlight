package connectapi_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/documenttest"
	"google.golang.org/protobuf/proto"
)

func TestCompoundQueryContract(t *testing.T) {
	const collection = "orders"
	stringField, int64Field := document.StringField, document.Int64Field
	store := newTestStore(t,
		document.IndexDefinition{Collection: collection, Name: "compound", Fields: []document.IndexField{
			{Path: []string{"status"}, Type: stringField},
			{Path: []string{"opened"}, Type: int64Field},
			{Path: []string{"reference"}, Type: stringField},
		}},
		document.IndexDefinition{Collection: collection, Name: "opened", Fields: []document.IndexField{{Path: []string{"opened"}, Type: int64Field}}},
		document.IndexDefinition{Collection: collection, Name: "decimal_opened", Fields: []document.IndexField{{Path: []string{"opened"}, Type: document.DecimalField}}},
		document.IndexDefinition{Collection: collection, Name: "nested", Fields: []document.IndexField{{Path: []string{"customer", "country"}, Type: stringField}}},
		document.IndexDefinition{Collection: collection, Name: "dotted", Fields: []document.IndexField{{Path: []string{"customer.country"}, Type: stringField}}},
	)
	client := testClient(store)
	items := []struct{ id, body string }{
		{"a", `{"status":"active","opened":9007199254740992,"reference":"a","customer":{"country":"FR"},"customer.country":"DE"}`},
		{"b", `{"status":"active","opened":9007199254740992,"reference":"a\u0000"}`},
		{"c", `{"status":"active","opened":9007199254740992,"reference":"a\u0000"}`},
		{"d", `{"status":"active","opened":9007199254740993,"reference":"z"}`},
		{"incomplete", `{"status":"active","opened":0,"reference":null}`},
		{"low", `{"status":"done","opened":-9223372036854775808,"reference":"a"}`},
		{"zero", `{"status":"done","opened":0,"reference":"a"}`},
		{"high", `{"status":"done","opened":9223372036854775807,"reference":"z"}`},
		{"object", `{"status":"active","opened":{},"reference":"a"}`},
		{"array", `{"status":"active","opened":[],"reference":"a"}`},
		{"decimal", `{"status":"active","opened":1.0,"reference":"a"}`},
		{"exponent", `{"status":"active","opened":1e0,"reference":"a"}`},
		{"overflow", `{"status":"active","opened":9223372036854775808,"reference":"a"}`},
		{"string", `{"status":"active","opened":"1","reference":"a"}`},
	}
	for _, item := range items {
		apply(t, client, putIfAbsent(&pb.DocumentKey{Collection: collection, Id: item.id}, item.body))
	}
	apply(t, client, putIfAbsent(&pb.DocumentKey{Collection: "other", Id: "outside"}, items[0].body))
	for _, wire := range []struct {
		name    string
		options []connect.ClientOption
	}{
		{name: "binary"},
		{name: "json", options: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(wire.name, func(t *testing.T) {
			client := testClient(store, wire.options...)
			for _, tc := range []struct {
				name, index string
				equal       []*pb.Scalar
				interval    *pb.Range
				want        []string
			}{
				{name: "leading equality", index: "compound", equal: []*pb.Scalar{stringOperand("active")}, want: []string{"a", "b", "c", "d"}},
				{name: "two equalities and range", index: "compound", equal: []*pb.Scalar{stringOperand("active"), intOperand(9007199254740992)},
					interval: &pb.Range{Lower: stringOperand("a\x00"), Upper: stringOperand("z")}, want: []string{"b", "c"}},
				{name: "full tuple", index: "compound", equal: []*pb.Scalar{stringOperand("active"), intOperand(9007199254740992), stringOperand("a\x00")}, want: []string{"b", "c"}},
				{name: "range on leading field", index: "compound", interval: &pb.Range{Lower: stringOperand("act"), Upper: stringOperand("done")}, want: []string{"a", "b", "c", "d"}},
				{name: "upper omitted stays in prefix", index: "compound", equal: []*pb.Scalar{stringOperand("active")}, interval: &pb.Range{Lower: intOperand(9007199254740993)}, want: []string{"d"}},
				{name: "lower omitted stays in prefix", index: "compound", equal: []*pb.Scalar{stringOperand("done")}, interval: &pb.Range{Upper: intOperand(0)}, want: []string{"low"}},
				{name: "adjacent integers", index: "opened", interval: &pb.Range{Lower: intOperand(9007199254740992), Upper: intOperand(9007199254740993)}, want: []string{"a", "b", "c"}},
				{name: "equal integers", index: "opened", interval: &pb.Range{Lower: intOperand(0), Upper: intOperand(0)}},
				{name: "equivalent decimal bounds", index: "decimal_opened", interval: &pb.Range{
					Lower: &pb.Scalar{Value: &pb.Scalar_DecimalValue{DecimalValue: "1.0"}},
					Upper: &pb.Scalar{Value: &pb.Scalar_DecimalValue{DecimalValue: "1e0"}},
				}},
				{name: "exact signed order", index: "opened", interval: &pb.Range{Lower: intOperand(math.MinInt64)}, want: []string{"low", "incomplete", "zero", "a", "b", "c", "d", "high"}},
				{name: "single field equality at maximum", index: "opened", equal: []*pb.Scalar{intOperand(math.MaxInt64)}, want: []string{"high"}},
				{name: "nested path", index: "nested", equal: []*pb.Scalar{stringOperand("FR")}, want: []string{"a"}},
				{name: "literal dotted path", index: "dotted", equal: []*pb.Scalar{stringOperand("DE")}, want: []string{"a"}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					request := &pb.QueryRequest{Namespace: "test", Collection: collection, Index: tc.index, EqualPrefix: tc.equal, NextRange: tc.interval, PageSize: 1}
					var ids []string
					for range len(tc.want) + 1 {
						page := readQuery(t, client, request)
						for _, doc := range page.GetDocuments() {
							ids = append(ids, doc.GetKey().GetId())
							if doc.GetKey().GetCollection() != collection || doc.GetUpdateTime().CheckValid() != nil || doc.GetCreateTime().CheckValid() != nil {
								t.Fatalf("bad document metadata: %v", doc)
							}
						}
						request.PageToken = page.GetNextPageToken()
						if request.PageToken == "" {
							break
						}
					}
					if !slices.Equal(tc.want, ids) || request.PageToken != "" {
						t.Fatalf("paginated ids = %v, want %v", ids, tc.want)
					}
				})
			}
			first := &pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", EqualPrefix: []*pb.Scalar{stringOperand("active")}, PageSize: 1}
			token := readQuery(t, client, first).GetNextPageToken()
			if token == "" {
				t.Fatal("missing Query token")
			}
			for _, tc := range []struct {
				query *pb.QueryRequest
				code  connect.Code
			}{
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "missing", EqualPrefix: first.EqualPrefix}, connect.CodeFailedPrecondition},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound"}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", NextRange: &pb.Range{}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", NextRange: &pb.Range{Lower: intOperand(1), Upper: intOperand(0)}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", NextRange: &pb.Range{Lower: intOperand(0), Upper: stringOperand("0")}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", NextRange: &pb.Range{Lower: intOperand(0), Upper: intOperand(0)}, PageToken: token}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", EqualPrefix: []*pb.Scalar{{}}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", EqualPrefix: []*pb.Scalar{stringOperand("0")}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", EqualPrefix: []*pb.Scalar{intOperand(1), intOperand(2)}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", EqualPrefix: []*pb.Scalar{intOperand(0)}, NextRange: &pb.Range{Lower: intOperand(1)}}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", EqualPrefix: []*pb.Scalar{stringOperand(strings.Repeat("x", document.MaxIndexStringBytes+1))}}, connect.CodeResourceExhausted},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", EqualPrefix: []*pb.Scalar{stringOperand("done")}, PageToken: token}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", EqualPrefix: first.EqualPrefix, NextRange: &pb.Range{Lower: intOperand(0)}, PageToken: token}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "opened", EqualPrefix: []*pb.Scalar{intOperand(0)}, PageToken: token}, connect.CodeInvalidArgument},
				{&pb.QueryRequest{Namespace: "test", Collection: collection, Index: "compound", EqualPrefix: first.EqualPrefix, PageToken: "@"}, connect.CodeInvalidArgument},
			} {
				_, err := client.Query(t.Context(), connect.NewRequest(tc.query))
				requireCode(t, err, tc.code)
			}
			_, err := client.List(t.Context(), connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: collection, PageToken: token}))
			requireCode(t, err, connect.CodeInvalidArgument)
			list, err := client.List(t.Context(), connect.NewRequest(&pb.ListRequest{Namespace: "test", Collection: collection, PageSize: 1}))
			if err != nil {
				t.Fatal(err)
			}
			withListToken := proto.CloneOf(first)
			withListToken.PageToken = list.Msg.GetNextPageToken()
			_, err = client.Query(t.Context(), connect.NewRequest(withListToken))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
}

func TestQueryMaximumKeyAndEncodedPageLimit(t *testing.T) {
	const count = 18
	collection := strings.Repeat("c", document.MaxCollectionBytes)
	index := strings.Repeat("i", document.MaxIndexNameBytes)
	term := strings.Repeat("\x00", document.MaxIndexStringBytes)
	content := map[string]string{"a": term, "b": term, "c": term, "d": term, "padding": ""}
	small, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	content["padding"] = strings.Repeat("x", document.MaxBodyBytes-len(small))
	body, err := json.Marshal(content)
	if err != nil || len(body) != document.MaxBodyBytes {
		t.Fatalf("fixture length %d, err %v", len(body), err)
	}
	fields := make([]document.IndexField, 0, 4)
	for _, name := range []string{"a", "b", "c", "d"} {
		fields = append(fields, document.IndexField{Path: []string{name}, Type: document.StringField})
	}
	store := newTestStore(t, document.IndexDefinition{Collection: collection, Name: index, Fields: fields})
	id := func(i int) string { return fmt.Sprintf("%02d%s", i, strings.Repeat("d", document.MaxIDBytes-2)) }
	client := testClient(store)
	for i := range count {
		apply(t, client, putIfAbsent(&pb.DocumentKey{Collection: collection, Id: id(i)}, string(body)))
	}
	for _, wire := range []struct {
		name    string
		options []connect.ClientOption
	}{
		{name: "binary"},
		{name: "json", options: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(wire.name, func(t *testing.T) {
			client := testClient(store, wire.options...)
			request := &pb.QueryRequest{Namespace: "test",
				Collection: collection, Index: index, PageSize: document.MaxPageSize,
				EqualPrefix: []*pb.Scalar{stringOperand(term), stringOperand(term), stringOperand(term), stringOperand(term)},
			}
			first := readQuery(t, client, request)
			if n := len(first.GetDocuments()); n == 0 || n >= count || first.GetNextPageToken() == "" {
				t.Fatalf("encoded page limit failed: %d documents", n)
			}
			metadata := proto.CloneOf(request)
			metadata.Mask = &pb.DocumentMask{}
			metadata.PageToken = first.GetNextPageToken()
			tail := readQuery(t, client, metadata)
			if tail.GetNextPageToken() != "" || len(tail.GetDocuments()) != count-len(first.GetDocuments()) {
				t.Fatalf("metadata continuation yielded %d documents", len(tail.GetDocuments()))
			}
			for i, doc := range tail.GetDocuments() {
				if doc.GetKey().GetId() != id(len(first.GetDocuments())+i) || len(doc.GetFields()) != 0 {
					t.Fatalf("unexpected metadata after continuation: %v", doc)
				}
			}
			metadata.PageToken = ""
			projected := readQuery(t, client, metadata)
			if projected.GetNextPageToken() != "" || len(projected.GetDocuments()) != count {
				t.Fatalf("metadata-only query should fit in one page: %v", projected)
			}
			all := first.GetDocuments()
			for next := first.GetNextPageToken(); next != ""; {
				request.PageToken = next
				page := readQuery(t, client, request)
				all = append(all, page.GetDocuments()...)
				next = page.GetNextPageToken()
			}
			if len(all) != count {
				t.Fatalf("pagination yielded %d documents", len(all))
			}
			for i, doc := range all {
				if doc.GetKey().GetId() != id(i) || !proto.Equal(documenttest.Fields(doc), documenttest.Object(string(body))) {
					t.Fatalf("document %d came back with wrong body size or ID", i)
				}
			}
		})
	}
}

func readQuery(t *testing.T, client pbconnect.DocumentServiceClient, request *pb.QueryRequest) *pb.QueryResponse {
	t.Helper()
	response, err := client.Query(t.Context(), connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg
}

func stringOperand(s string) *pb.Scalar {
	return &pb.Scalar{Value: &pb.Scalar_StringValue{StringValue: s}}
}

func intOperand(n int64) *pb.Scalar {
	return &pb.Scalar{Value: &pb.Scalar_IntegerValue{IntegerValue: n}}
}
