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
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func liveClient(t *testing.T) (context.Context, pbconnect.DocumentServiceClient) {
	t.Helper()
	return liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_URL"))
}

func liveClientAt(t *testing.T, baseURL string) (context.Context, pbconnect.DocumentServiceClient) {
	t.Helper()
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
	client := pbconnect.NewDocumentServiceClient(&http.Client{Transport: transport, Timeout: 20 * time.Second}, baseURL)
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

func apply(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, ops ...*pb.Operation) *timestamppb.Timestamp {
	t.Helper()
	res, err := client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: liveNamespace(ctx), Batch: ops}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetUpdateTime()
}

func read(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, id string) *pb.Document {
	t.Helper()
	res, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: orderKey(id)}))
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
	return &pb.QueryRequest{Namespace: "flashlight", Collection: "orders", Index: "by_status", PageSize: 100,
		NextRange: &pb.Range{Lower: &pb.Scalar{Value: &pb.Scalar_StringValue{StringValue: "a"}}}}
}

func query(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, request *pb.QueryRequest) *pb.QueryResponse {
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

	batch, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Namespace: "flashlight",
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

	list := &pb.ListRequest{Namespace: "flashlight", Collection: "orders", PageSize: 100}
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
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "flashlight", Batch: []*pb.Operation{order("missing", "apple", ""), checks[0]}}))
	requireCode(t, err, connect.CodeAborted)
	_, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: orderKey("missing")}))
	requireCode(t, err, connect.CodeNotFound)

	// Each Put requires a guard, a document and four covering rows.
	// The three extra absence checks take the transaction from 126 to 129.
	count := make([]*pb.Operation, 0, 24)
	for i := range 21 {
		count = append(count, order(fmt.Sprintf("test-%02d", i), "count", ""))
	}
	for i := range 3 {
		count = append(count, &pb.Operation{
			Key:             orderKey(fmt.Sprintf("absent-%d", i)),
			CurrentDocument: &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: false}},
			Change:          &pb.Operation_Check{Check: &pb.Check{}},
		})
	}
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "flashlight", Batch: count}))
	requireCode(t, err, connect.CodeResourceExhausted)
	large := make([]*pb.Operation, 5)
	for i := range large {
		large[i] = order(fmt.Sprintf("wire-%02d", i), "large", strings.Repeat("x", 220<<10))
	}
	_, err = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "flashlight", Batch: large}))
	requireCode(t, err, connect.CodeResourceExhausted)
	for _, op := range append(count, large...) {
		_, err = client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: op.Key}))
		requireCode(t, err, connect.CodeNotFound)
	}
	// Remove just one check. All 21 Puts must commit at the 128-entry limit.
	atLimit := apply(t, ctx, client, count[:23]...)
	if atLimit.CheckValid() != nil {
		t.Fatalf("invalid update time at the 128-entry limit: %v", atLimit)
	}
	keys := make([]*pb.DocumentKey, 23)
	for i := range keys {
		keys[i] = count[i].Key
	}
	committed, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Namespace: "flashlight", Keys: keys}))
	if err != nil || len(committed.Msg.GetResults()) != len(keys) {
		t.Fatalf("read 128-entry batch: %v, %v", committed, err)
	}
	for i, result := range committed.Msg.GetResults() {
		if i < 21 {
			if !proto.Equal(result.GetFound().GetKey(), keys[i]) || !proto.Equal(result.GetFound().GetUpdateTime(), atLimit) {
				t.Fatalf("missing or inconsistent Put %d at limit: %v", i, result)
			}
		} else if !proto.Equal(result.GetMissing(), keys[i]) {
			t.Fatalf("absence check wrote a document: %v", result)
		}
	}

	move := order("a", "pear", "after")
	move.CurrentDocument = updated(changed)
	// Both Puts share one time. The surviving "a" records the deleted key's
	// last update time across the two test processes and service restarts.
	prior := apply(t, ctx, client, move, order(deletedID, "gone", "original"))
	apply(t, ctx, client, &pb.Operation{
		Key: orderKey(deletedID), CurrentDocument: updated(prior),
		Change: &pb.Operation_Delete{Delete: &pb.Delete{}},
	})
	request = statusRange()
	request.NextRange.Upper = &pb.Scalar{Value: &pb.Scalar_StringValue{StringValue: "b"}}
	if removed := query(t, ctx, client, request); len(removed.GetDocuments()) != 0 {
		t.Fatalf("old tuple still visible after move: %v", removed)
	}
	checkConcurrentOrders(t, ctx, client)
}

func checkConcurrentOrders(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient) {
	t.Helper()
	parallel := func(a, b *pb.Operation) [2]error {
		start := make(chan struct{})
		var errs [2]error
		var wg sync.WaitGroup
		for i, op := range []*pb.Operation{a, b} {
			wg.Go(func() {
				<-start
				_, errs[i] = client.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "flashlight", Batch: []*pb.Operation{op}}))
			})
		}
		close(start)
		wg.Wait()
		return errs
	}
	for _, err := range parallel(order("left", "parallel", "one"), order("right", "parallel", "two")) {
		if err != nil {
			t.Fatalf("disjoint Put: %v", err)
		}
	}
	left := read(t, ctx, client, "left")
	right := read(t, ctx, client, "right")
	if left.GetFields()["payload"].GetStringValue() != "one" || right.GetFields()["payload"].GetStringValue() != "two" {
		t.Fatal("disjoint writes did not both persist")
	}
	a, b := order("left", "parallel", "winner-a"), order("left", "parallel", "winner-b")
	a.CurrentDocument, b.CurrentDocument = updated(left.GetUpdateTime()), updated(left.GetUpdateTime())
	results := parallel(a, b)
	winner := 0
	if results[0] != nil {
		winner = 1
	}
	if results[winner] != nil || results[1-winner] == nil || connect.CodeOf(results[1-winner]) != connect.CodeAborted {
		t.Fatalf("expected one successful guarded update and one stale update: %v", results)
	}
	got := read(t, ctx, client, "left")
	if got.GetFields()["payload"].GetStringValue() != []string{"winner-a", "winner-b"}[winner] {
		t.Fatalf("wrong guarded update survived: %v", got)
	}
}

func TestLiveHitchPeer(t *testing.T) {
	ctx, first := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	created := apply(t, ctx, first, order("peer", "early", "original"))
	_, err := first.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "secondary", Batch: []*pb.Operation{order("peer", "other", "isolated")}}))
	if err != nil {
		t.Fatal(err)
	}
	isolated, err := peer.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "secondary", Key: orderKey("peer")}))
	if err != nil || isolated.Msg.Document.GetFields()["payload"].GetStringValue() != "isolated" {
		t.Fatalf("secondary namespace: %v %v", isolated, err)
	}
	if read(t, ctx, first, "peer").GetFields()["payload"].GetStringValue() != "original" {
		t.Fatal("secondary write changed primary namespace")
	}
	// Both Namespaces expose the same collection and index. Replicas can
	// continue a page within its original Namespace only.
	list := &pb.ListRequest{Namespace: "flashlight", Collection: "orders", PageSize: 1}
	page, e := first.List(ctx, connect.NewRequest(list))
	if e != nil || page.Msg.NextPageToken == "" {
		t.Fatal("List token", page, e)
	}
	list.PageToken = page.Msg.NextPageToken
	if _, e = peer.List(ctx, connect.NewRequest(list)); e != nil {
		t.Fatal("List replica", e)
	}
	list.Namespace = "secondary"
	if _, e = peer.List(ctx, connect.NewRequest(list)); connect.CodeOf(e) != connect.CodeInvalidArgument {
		t.Fatal("List crossed Namespace", e)
	}
	q := statusRange()
	q.PageSize = 1
	q.PageToken = query(t, ctx, first, q).NextPageToken
	if q.PageToken == "" {
		t.Fatal("missing Query token")
	}
	query(t, ctx, peer, q)
	q.Namespace = "secondary"
	if _, e = peer.Query(ctx, connect.NewRequest(q)); connect.CodeOf(e) != connect.CodeInvalidArgument {
		t.Fatal("Query crossed Namespace", e)
	}
	q.PageToken = ""
	rows := query(t, ctx, peer, q).Documents
	if len(rows) != 1 || rows[0].GetFields()["payload"].GetStringValue() != "isolated" {
		t.Fatal("secondary index", rows)
	}
	move := order("peer", "shifted", "changed")
	move.CurrentDocument = updated(created)
	moved := apply(t, ctx, peer, move)

	// A request routed back to the first Server must merge the patch
	// against the body committed by the peer.
	patch := order("peer", "", "patched")
	patch.CurrentDocument = &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: true}}
	patch.GetPut().UpdateMask = &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"payload"}}}}
	patched := apply(t, ctx, first, patch)
	doc := read(t, ctx, peer, "peer")
	if !patched.AsTime().After(moved.AsTime()) || !proto.Equal(doc.GetCreateTime(), created) ||
		!proto.Equal(doc.GetUpdateTime(), patched) || doc.GetFields()["status"].GetStringValue() != "shifted" ||
		doc.GetFields()["payload"].GetStringValue() != "patched" {
		t.Fatalf("stale patch after peer update: %v", doc)
	}
	byStatus := func(status string) []*pb.Document {
		return query(t, ctx, peer, &pb.QueryRequest{Namespace: "flashlight", Collection: "orders", Index: "by_status",
			EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: status}}}}).GetDocuments()
	}
	if old := byStatus("early"); len(old) != 0 {
		t.Fatalf("stale tuple after peer update: %v", old)
	}
	if rows := byStatus("shifted"); len(rows) != 1 || !proto.Equal(rows[0], doc) {
		t.Fatalf("stale covering row after peer update: %v", rows)
	}

	// A guard returned by either Server must be valid on the other.
	next := order("peer", "shifted", "final")
	next.CurrentDocument = updated(patched)
	final := apply(t, ctx, peer, next)
	if !final.AsTime().After(patched.AsTime()) || !proto.Equal(read(t, ctx, first, "peer").GetUpdateTime(), final) {
		t.Fatal("lost peer update")
	}
}

const deletedID = "0-deleted" // Sorts before the first live document, "a".

func checkDeletedOrder(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, prior *timestamppb.Timestamp) {
	t.Helper()
	key := orderKey(deletedID)
	_, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: key}))
	requireCode(t, err, connect.CodeNotFound)
	batch, err := client.BatchGet(ctx, connect.NewRequest(&pb.BatchGetRequest{Namespace: "flashlight", Keys: []*pb.DocumentKey{key}}))
	if err != nil || len(batch.Msg.GetResults()) != 1 || !proto.Equal(batch.Msg.GetResults()[0].GetMissing(), key) {
		t.Fatalf("BatchGet of deleted key after restart: %v, %v", batch, err)
	}
	list := &pb.ListRequest{Namespace: "flashlight", Collection: "orders", PageSize: 1}
	page, err := client.List(ctx, connect.NewRequest(list))
	if err != nil || len(page.Msg.GetDocuments()) != 0 || page.Msg.GetNextPageToken() == "" {
		t.Fatalf("expected an empty page with a continuation for the deletion marker: %v, %v", page, err)
	}
	list.PageToken = page.Msg.GetNextPageToken()
	page, err = client.List(ctx, connect.NewRequest(list))
	if err != nil || !slices.Equal(ids(page.Msg.GetDocuments()), []string{"a"}) {
		t.Fatalf("List did not advance past the marker: %v, %v", page, err)
	}
	deleted := &pb.QueryRequest{Namespace: "flashlight", Collection: "orders", Index: "by_status",
		EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "gone"}}}}
	if got := query(t, ctx, client, deleted); len(got.GetDocuments()) != 0 || got.GetNextPageToken() != "" {
		t.Fatalf("deleted covering row survived restart: %v", got)
	}
	stale := order(deletedID, "gone", "stale")
	stale.CurrentDocument = updated(prior)
	req := &pb.ApplyRequest{Namespace: "flashlight", Batch: []*pb.Operation{stale}}
	_, err = client.Apply(ctx, connect.NewRequest(req))
	requireCode(t, err, connect.CodeNotFound)
	stamp := apply(t, ctx, client, order(deletedID, "reborn", "new"))
	if stamp.CheckValid() != nil || !stamp.AsTime().After(prior.AsTime()) {
		t.Fatalf("recreation time %v must exceed the previous update %v", stamp, prior)
	}
	_, err = client.Apply(ctx, connect.NewRequest(req))
	requireCode(t, err, connect.CodeAborted)
	doc := read(t, ctx, client, deletedID)
	if !proto.Equal(doc.GetCreateTime(), stamp) || !proto.Equal(doc.GetUpdateTime(), stamp) || doc.GetFields()["payload"].GetStringValue() != "new" {
		t.Fatalf("incorrect recreated document: %v", doc)
	}
}

func TestLiveHitchReopen(t *testing.T) {
	ctx, client := liveClient(t)
	before := read(t, ctx, client, "a")
	checkDeletedOrder(t, ctx, client, before.GetUpdateTime())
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
		t.Fatalf("update time regressed after restart: %v, previous %v", stamp, before.GetUpdateTime())
	}
	apply(t, ctx, client, &pb.Operation{Key: orderKey("a"), CurrentDocument: updated(stamp), Change: &pb.Operation_Delete{Delete: &pb.Delete{}}})
	if got := query(t, ctx, client, rangeRequest).GetDocuments(); len(got) != 0 {
		t.Fatalf("covering index retained a deleted row: %v", got)
	}
}

type replayKey struct{}

func liveNamespace(ctx context.Context) string {
	if ctx.Value(replayKey{}) != nil {
		return "replay"
	}
	return "flashlight"
}
