package connectapi_test

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestBatchGetExactProtoJSONResponseLimit(t *testing.T) {
	const count = 17
	stamp := &timestamppb.Timestamp{Seconds: 123, Nanos: 123456000}
	base := strings.Repeat("x", 246500)
	store := &batchGetTestStore{}
	request := &pb.BatchGetRequest{}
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
	key := &pb.DocumentKey{Collection: "items", Id: "large"}
	doc := &pb.Document{
		Key: key, CreateTime: stamp, UpdateTime: stamp,
		Fields: map[string]*pb.Value{"payload": {Kind: &pb.Value_StringValue{StringValue: strings.Repeat("x", 250000)}}},
	}
	request := &pb.BatchGetRequest{}
	store := &batchGetTestStore{}
	for range document.MaxBatchGetKeys {
		request.Keys = append(request.Keys, key)
		store.results = append(store.results, document.LookupResult{Key: document.KeyFromProto(key), Document: doc, Found: true})
	}
	for _, tc := range []struct {
		name string
		opts []connect.ClientOption
	}{
		{name: "binary"},
		{name: "ProtoJSON", opts: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store.reads = 0
			client := testClient(store, tc.opts...)
			_, err := client.BatchGet(t.Context(), connect.NewRequest(request))
			requireCode(t, err, connect.CodeResourceExhausted)
			if store.reads != 17 {
				t.Fatalf("BatchGet read %d results, want stop after reading the seventeenth", store.reads)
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
