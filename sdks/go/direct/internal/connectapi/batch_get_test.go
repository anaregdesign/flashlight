package connectapi_test

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/connectapi"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestBatchGetExactProtoJSONResponseLimit(t *testing.T) {
	const count = 17
	stamp := &timestamppb.Timestamp{Seconds: 123, Nanos: 123456000}
	base := strings.Repeat("x", 246500)
	store := &batchGetTestStore{}
	request := &pb.BatchGetRequest{Namespace: "test"}
	response := &pb.BatchGetResponse{}
	var last *pb.Value_StringValue
	for i := range count {
		key := &pb.DocumentKey{Collection: "items", Id: fmt.Sprintf("%02d", i)}
		last = &pb.Value_StringValue{StringValue: base}
		doc := &pb.Document{
			Key: key, CreateTime: stamp, UpdateTime: stamp,
			Fields: map[string]*pb.Value{"payload": {Kind: last}},
		}
		request.Keys = append(request.Keys, key)
		response.Results = append(response.Results, &pb.BatchGetResult{Result: &pb.BatchGetResult_Found{Found: doc}})
		store.results = append(store.results, document.LookupResult{Key: document.KeyFromProto(key), Document: doc, Found: true})
	}
	encoded, err := protojson.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	baseBytes := len(encoded)
	client := testClient(store, connect.WithProtoJSON())
	for _, tc := range []struct {
		name string
		size int
	}{
		{name: "at limit", size: connectapi.MaxMessageBytes},
		{name: "one byte over", size: connectapi.MaxMessageBytes + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last.StringValue = base + strings.Repeat("x", tc.size-baseBytes)
			encoded, err := protojson.Marshal(response)
			if err != nil || len(encoded) != tc.size {
				t.Fatalf("fixture encoded to %d bytes, want %d, error %v", len(encoded), tc.size, err)
			}
			got, err := client.BatchGet(t.Context(), connect.NewRequest(request))
			if tc.size > connectapi.MaxMessageBytes {
				requireCode(t, err, connect.CodeResourceExhausted)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if n := len(got.Msg.GetResults()); n != count {
				t.Fatalf("exactly sized BatchGet returned %d results, want %d", n, count)
			}
		})
	}
}

func TestBatchGetStopsReadingAfterResponseLimit(t *testing.T) {
	stamp := &timestamppb.Timestamp{Seconds: 123, Nanos: 123456000}
	payload := strings.Repeat("x", 250000)
	for _, tc := range []struct {
		name     string
		protocol []connect.ClientOption
		repeated bool
		reads    int
	}{
		{name: "binary", reads: 17},
		{name: "ProtoJSON", protocol: []connect.ClientOption{connect.WithProtoJSON()}, reads: 17},
		{name: "binary repeated", repeated: true, reads: 1},
		{name: "ProtoJSON repeated", protocol: []connect.ClientOption{connect.WithProtoJSON()}, repeated: true, reads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := &pb.BatchGetRequest{Namespace: "test"}
			store := &batchGetTestStore{}
			for i := range document.MaxBatchGetKeys {
				if tc.repeated && i > 0 && i < document.MaxBatchGetKeys-1 {
					request.Keys = append(request.Keys, request.Keys[0])
					continue
				}
				key := &pb.DocumentKey{Collection: "items", Id: fmt.Sprintf("large-%02d", i)}
				doc := &pb.Document{
					Key: key, CreateTime: stamp, UpdateTime: stamp,
					Fields: map[string]*pb.Value{"payload": {Kind: &pb.Value_StringValue{StringValue: payload}}},
				}
				request.Keys = append(request.Keys, key)
				store.results = append(store.results, document.LookupResult{Key: document.KeyFromProto(key), Document: doc, Found: true})
			}
			client := testClient(store, tc.protocol...)
			_, err := client.BatchGet(t.Context(), connect.NewRequest(request))
			requireCode(t, err, connect.CodeResourceExhausted)
			if store.reads != tc.reads {
				t.Fatalf("BatchGet performed %d lookups, want %d", store.reads, tc.reads)
			}
		})
	}
}

func TestBatchGetRepeatedResultsKeepOrderAndMask(t *testing.T) {
	stamp := &timestamppb.Timestamp{Seconds: 123}
	a := &pb.DocumentKey{Collection: "items", Id: "a"}
	b := &pb.DocumentKey{Collection: "items", Id: "b"}
	c := &pb.DocumentKey{Collection: "items", Id: "c"}
	request := &pb.BatchGetRequest{Namespace: "test", Keys: []*pb.DocumentKey{a, b, a, c, b, c, a}, Mask: &pb.DocumentMask{}}
	for _, tc := range []struct {
		name string
		opts []connect.ClientOption
	}{{name: "binary"}, {name: "ProtoJSON", opts: []connect.ClientOption{connect.WithProtoJSON()}}} {
		t.Run(tc.name, func(t *testing.T) {
			entries := []document.LookupResult{{Key: document.KeyFromProto(a), Found: true}, {Key: document.KeyFromProto(b)}, {Key: document.KeyFromProto(c), Found: true}}
			for _, i := range []int{0, 2} {
				entries[i].Document = &pb.Document{
					Key: request.Keys[0], CreateTime: stamp, UpdateTime: stamp,
					Fields: map[string]*pb.Value{"payload": {Kind: &pb.Value_StringValue{StringValue: "hidden"}}},
				}
			}
			entries[2].Document.Key = c
			store := &batchGetTestStore{results: entries}
			got, err := testClient(store, tc.opts...).BatchGet(t.Context(), connect.NewRequest(request))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Msg.GetResults()) != len(request.Keys) || store.reads != len(entries) {
				t.Fatalf("BatchGet returned %d slots from %d reads", len(got.Msg.GetResults()), store.reads)
			}
			for i, want := range request.Keys {
				item := got.Msg.GetResults()[i]
				if want == b {
					if item.GetMissing().GetId() != want.GetId() {
						t.Fatalf("slot %d = %v, want missing %s", i, item, want.GetId())
					}
				} else if item.GetFound().GetKey().GetId() != want.GetId() || len(item.GetFound().GetFields()) != 0 {
					t.Fatalf("slot %d = %v, want masked %s", i, item, want.GetId())
				}
			}
		})
	}
}

type batchGetTestStore struct {
	document.Store
	results []document.LookupResult
	reads   int
}

func (s *batchGetTestStore) BatchGet(context.Context, []document.Key) iter.Seq2[document.LookupResult, error] {
	return func(yield func(document.LookupResult, error) bool) {
		for _, result := range s.results {
			s.reads++
			if !yield(result, nil) {
				return
			}
		}
	}
}
