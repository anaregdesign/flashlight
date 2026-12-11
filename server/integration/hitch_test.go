package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func liveClient(t *testing.T) (context.Context, flashlightv1connect.DocumentServiceClient) {
	t.Helper()
	baseURL := os.Getenv("FLASHLIGHT_TEST_URL")
	if baseURL == "" {
		t.Skip("run scripts/check-hitch.sh to start isolated Hitch Stores and Flashlight")
	}
	dir := os.Getenv("FLASHLIGHT_TEST_CERT_DIR")
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(bundle) {
		t.Fatal("invalid fixture CA")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}},
		ForceAttemptHTTP2: true}
	t.Cleanup(transport.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	t.Cleanup(cancel)
	client := flashlightv1connect.NewDocumentServiceClient(&http.Client{Transport: transport, Timeout: 20 * time.Second}, baseURL)
	return ctx, client
}

func orderKey(id string) *pb.DocumentKey {
	return &pb.DocumentKey{Collection: "orders", Id: id}
}

func order(id, status, payload string) *pb.Operation {
	return &pb.Operation{
		Key:             orderKey(id),
		CurrentDocument: &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: false}},
		Change: &pb.Operation_Put{Put: &pb.Put{Body: &pb.MapValue{Fields: map[string]*pb.Value{
			"status":  {Kind: &pb.Value_StringValue{StringValue: status}},
			"payload": {Kind: &pb.Value_StringValue{StringValue: payload}},
		}}}},
	}
}

func updated(at *timestamppb.Timestamp) *pb.Precondition {
	return &pb.Precondition{ConditionType: &pb.Precondition_UpdateTime{UpdateTime: at}}
}

func apply(t *testing.T, ctx context.Context, client flashlightv1connect.DocumentServiceClient, ops ...*pb.Operation) *timestamppb.Timestamp {
	t.Helper()
	res, err := client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Batch: ops}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetUpdateTime()
}

func read(t *testing.T, ctx context.Context, client flashlightv1connect.DocumentServiceClient, id string) *pb.Document {
	t.Helper()
	res, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: orderKey(id)}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetDocument()
}

func requireCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != code {
		t.Fatalf("want %v, got %v", code, err)
	}
}

func statusRange() *pb.QueryRequest {
	return &pb.QueryRequest{Collection: "orders", Index: "by_status", PageSize: 100,
		NextRange: &pb.Range{Lower: &pb.Scalar{Value: &pb.Scalar_StringValue{StringValue: "a"}}}}
}

func query(t *testing.T, ctx context.Context, client flashlightv1connect.DocumentServiceClient, request *pb.QueryRequest) *pb.QueryResponse {
	t.Helper()
	res, err := client.Query(ctx, connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

func ids(docs []*pb.Document) []string {
	out := make([]string, len(docs))
	for i, doc := range docs {
		out[i] = doc.GetKey().GetId()
	}
	return out
}

func TestLiveHitch(t *testing.T) {
	ctx, client := liveClient(t)
	first := apply(t, ctx, client, order("a", "apple", "before"), order("z", "zulu", "tail"))
	if first.CheckValid() != nil {
		t.Fatalf("cross-shard Put time = %v", first)
	}
	checks := []*pb.Operation{
		{Key: orderKey("a"), Change: &pb.Operation_Check{Check: &pb.Check{}}, CurrentDocument: updated(first)},
		{Key: orderKey("z"), Change: &pb.Operation_Check{Check: &pb.Check{}}, CurrentDocument: updated(first)},
	}
	if stamp := apply(t, ctx, client, checks...); stamp != nil {
		t.Fatalf("check-only batch returned an update time: %v", stamp)
	}

	batch, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{
		Keys: []*pb.DocumentKey{orderKey("z"), orderKey("missing"), orderKey("a"), orderKey("z")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	rows := batch.Msg.GetResults()
	if len(rows) != 4 || !proto.Equal(rows[0].GetFound().GetUpdateTime(), first) ||
		rows[0].GetFound().GetKey().GetId() != "z" || !proto.Equal(rows[0], rows[3]) ||
		rows[1].GetMissing().GetId() != "missing" || rows[2].GetFound().GetKey().GetId() != "a" ||
		!proto.Equal(rows[2].GetFound().GetUpdateTime(), first) {
		t.Fatalf("wrong cross-shard BatchGet results: %v", rows)
	}

	list := &pb.ListRequest{Collection: "orders", PageSize: 100}
	for _, want := range []string{"a", "z"} {
		res, err := client.List(ctx, connect.NewRequest(list))
		if err != nil || !slices.Equal(ids(res.Msg.GetDocuments()), []string{want}) {
			t.Fatalf("List shard page %s: %v, %v", want, res, err)
		}
		list.PageToken = res.Msg.GetNextPageToken()
		if want == "a" && list.PageToken == "" {
			t.Fatal("short List page did not return a continuation across shards")
		}
	}

	request := statusRange()
	page := query(t, ctx, client, request)
	if !slices.Equal(ids(page.GetDocuments()), []string{"a"}) || page.GetNextPageToken() == "" {
		t.Fatalf("first Query shard did not return a short page: %v", page)
	}
	request.PageToken = page.GetNextPageToken()
	if tail := query(t, ctx, client, request); !slices.Equal(ids(tail.GetDocuments()), []string{"z"}) {
		t.Fatalf("Query continuation across the split returned %v", tail)
	}

	patch := order("a", "", "after")
	patch.CurrentDocument = updated(first)
	patch.GetPut().UpdateMask = &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"payload"}}}}
	changed := apply(t, ctx, client, patch)
	row := query(t, ctx, client, statusRange()).GetDocuments()[0]
	if row.GetFields()["payload"].GetStringValue() != "after" || !proto.Equal(row.GetUpdateTime(), changed) ||
		!proto.Equal(row.GetCreateTime(), first) {
		t.Fatalf("unchanged tuple returned a stale covering record: %v", row)
	}
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Batch: []*pb.Operation{order("missing", "apple", ""), checks[0]}}))
	requireCode(t, err, connect.CodeAborted)
	_, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: orderKey("missing")}))
	requireCode(t, err, connect.CodeNotFound)

	count := make([]*pb.Operation, 22)
	for i := range count {
		count[i] = order(fmt.Sprintf("test-%02d", i), "count", "")
	}
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Batch: count}))
	requireCode(t, err, connect.CodeResourceExhausted)
	large := make([]*pb.Operation, 5)
	for i := range large {
		large[i] = order(fmt.Sprintf("wire-%02d", i), "large", strings.Repeat("x", 220<<10))
	}
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Batch: large}))
	requireCode(t, err, connect.CodeResourceExhausted)
	for _, op := range append(count, large...) {
		_, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: op.Key}))
		requireCode(t, err, connect.CodeNotFound)
	}
	// Trim to exactly 128 checks and mutations, including the clock.
	apply(t, ctx, client, count[:21]...)

	move := order("a", "pear", "after")
	move.CurrentDocument = updated(changed)
	apply(t, ctx, client, move)
	request = statusRange()
	request.NextRange.Upper = &pb.Scalar{Value: &pb.Scalar_StringValue{StringValue: "b"}}
	if removed := query(t, ctx, client, request); len(removed.GetDocuments()) != 0 {
		t.Fatalf("old tuple still visible after move: %v", removed)
	}
}

func TestLiveHitchReopen(t *testing.T) {
	ctx, client := liveClient(t)
	before := read(t, ctx, client, "a")
	if before.GetFields()["status"].GetStringValue() != "pear" || before.GetFields()["payload"].GetStringValue() != "after" {
		t.Fatalf("acknowledged document did not survive reopen: %v", before)
	}
	rangeRequest := statusRange()
	rangeRequest.EqualPrefix = []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "pear"}}}
	rangeRequest.NextRange = nil
	if got := query(t, ctx, client, rangeRequest).GetDocuments(); len(got) != 1 || !proto.Equal(got[0], before) {
		t.Fatalf("covering index did not survive reopen: %v", got)
	}
	patch := order("a", "pear", "reopened")
	patch.CurrentDocument = updated(before.GetUpdateTime())
	stamp := apply(t, ctx, client, patch)
	if stamp.CheckValid() != nil || !stamp.AsTime().After(before.GetUpdateTime().AsTime()) {
		t.Fatalf("update clock regressed after restart: %v, previous %v", stamp, before.GetUpdateTime())
	}
	apply(t, ctx, client, &pb.Operation{Key: orderKey("a"), CurrentDocument: updated(stamp), Change: &pb.Operation_Delete{Delete: &pb.Delete{}}})
	if got := query(t, ctx, client, rangeRequest).GetDocuments(); len(got) != 0 {
		t.Fatalf("covering index retained a deleted row: %v", got)
	}
}
