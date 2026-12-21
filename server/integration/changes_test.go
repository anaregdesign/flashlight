package integration

import (
	"bytes"
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The fixture runs these stages on the same Keyspace, starting the
// projection worker after the first stage and restarting it after the repair.
func ticket(id, status, payload string) *pb.Operation {
	op := order(id, status, payload)
	op.Key.Collection = "tickets"
	return op
}

func removeTicket(id string) *pb.Operation {
	return &pb.Operation{Key: &pb.DocumentKey{Collection: "tickets", Id: id},
		Change: &pb.Operation_Delete{Delete: &pb.Delete{}}}
}

func ticketQuery(status string) *pb.QueryRequest {
	return &pb.QueryRequest{Namespace: "flashlight", Collection: "tickets", Index: "by_status", AllowEventual: true,
		EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: status}}}}
}

func projectionState(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, status string) ([]*pb.Document, uint64) {
	t.Helper()
	req := ticketQuery(status)
	var docs []*pb.Document
	for {
		page := query(t, ctx, client, req)
		docs = append(docs, page.Documents...)
		if page.NextPageToken == "" {
			break
		}
		if req.PageToken == page.NextPageToken {
			t.Fatal("ticket query failed to advance")
		}
		req.PageToken = page.NextPageToken
	}
	count, err := client.Count(ctx, connect.NewRequest(&pb.CountRequest{Namespace: "flashlight",
		Collection: req.Collection, Index: req.Index, Tuple: req.EqualPrefix,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return docs, count.Msg.Count
}

func waitForTickets(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, status string, want ...string) {
	t.Helper()
	// The source is quiescent for this assertion. Comparing the whole image
	// catches a stale payload even when the indexed tuple has not changed.
	var expected []*pb.Document
	for _, id := range want {
		result, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: &pb.DocumentKey{Collection: "tickets", Id: id}}))
		if err != nil {
			t.Fatal(err)
		}
		doc := result.Msg.Document
		if doc.GetFields()["status"].GetStringValue() != status {
			t.Fatalf("unexpected primary for %q: %v", id, doc)
		}
		expected = append(expected, doc)
	}
	for {
		docs, count := projectionState(t, ctx, client, status)
		if count == uint64(len(want)) && slices.EqualFunc(docs, expected, func(a, b *pb.Document) bool { return proto.Equal(a, b) }) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %q %v, got %v and count %d: %v", status, want, docs, count, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

const ticketConsumer = "ticket-audit"

type ticketWatch struct {
	stream *connect.ServerStreamForClient[pb.WatchChangesResponse]
	cancel context.CancelFunc
}

func watchTickets(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, origin bool) *ticketWatch {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	stream, err := client.WatchChanges(ctx, connect.NewRequest(&pb.WatchChangesRequest{Namespace: liveNamespace(ctx), Consumer: ticketConsumer, RequireOrigin: origin}))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	return &ticketWatch{stream: stream, cancel: cancel}
}

func (w *ticketWatch) close() {
	w.cancel()
	_ = w.stream.Close()
}

func (w *ticketWatch) receive(t *testing.T) *pb.WatchChangesResponse {
	t.Helper()
	if !w.stream.Receive() {
		t.Fatalf("ticket watch ended: %v", w.stream.Err())
	}
	page := w.stream.Msg()
	if page.OffsetExpired || page.OldestOffset > page.NextOffset || page.NextOffset > page.EndOffset ||
		uint64(len(page.Changes)) > page.EndOffset-page.NextOffset || len(page.Changes) > 32 ||
		len(page.Changes) == 0 && (len(page.AckToken) != 0 || page.NextOffset != page.EndOffset) ||
		len(page.Changes) > 0 && len(page.AckToken) != 32 {
		t.Fatalf("invalid or expired ticket delivery: %v", page)
	}
	return page
}

func requireWatchError(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, request *pb.WatchChangesRequest, code connect.Code) {
	t.Helper()
	stream, err := client.WatchChanges(ctx, connect.NewRequest(request))
	if err == nil {
		defer stream.Close()
		if stream.Receive() {
			t.Fatalf("unexpected subscription: %v", stream.Msg())
		}
		err = stream.Err()
	}
	requireCode(t, err, code)
}

func TestLiveChanges(t *testing.T) {
	ctx, first := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	requireWatchError(t, ctx, first, &pb.WatchChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, Partition: 1}, connect.CodeInvalidArgument)
	watch := watchTickets(t, ctx, first, true)
	defer func() { watch.close() }()
	if ready := watch.receive(t); ready.EndOffset != 0 {
		t.Fatalf("expected empty readiness frame: %v", ready)
	}
	requireWatchError(t, ctx, peer, &pb.WatchChangesRequest{Namespace: "flashlight", Consumer: "other"}, connect.CodeAborted)

	a := ticket("a", "open", "initial")
	created := apply(t, ctx, first, a)
	// Receive the first push before writing the rest, so that a reconnect
	// must preserve an outstanding range even as the log grows.
	firstPush := watch.receive(t)
	for len(firstPush.Changes) == 0 {
		firstPush = watch.receive(t)
	}
	if firstPush.NextOffset != 0 || firstPush.EndOffset != 1 {
		t.Fatalf("first push: %v", firstPush)
	}
	watch.close()

	remove := removeTicket("a")
	remove.CurrentDocument = updated(created)
	apply(t, ctx, peer, remove)
	apply(t, ctx, first, removeTicket("a"))
	recreated := apply(t, ctx, peer, ticket("a", "open", "reopened"))
	if !recreated.AsTime().After(created.AsTime()) {
		t.Fatal("recreation did not advance the document clock")
	}
	apply(t, ctx, first, &pb.Operation{Key: a.Key, CurrentDocument: updated(recreated), Change: &pb.Operation_Check{Check: &pb.Check{}}})
	both := apply(t, ctx, peer, ticket("b", "open", "second"), ticket("c", "hold", "third"))

	// Neither an aborted transaction nor an unenrolled collection emits events.
	_, err := first.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Namespace: "flashlight", Batch: []*pb.Operation{ticket("ghost", "open", ""), a}}))
	requireCode(t, err, connect.CodeAlreadyExists)
	outside := order("outside", "open", "")
	outside.Key.Collection = "untracked"
	apply(t, ctx, first, outside)

	req := ticketQuery("open")
	req.AllowEventual = false
	_, err = first.Query(ctx, connect.NewRequest(req))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if docs, count := projectionState(t, ctx, peer, "open"); len(docs) != 0 || count != 0 {
		t.Fatalf("worker has not started, got %v and count %d", docs, count)
	}

	watch = watchTickets(t, ctx, peer, false)
	again := watch.receive(t)
	if again.NextOffset != firstPush.NextOffset || !bytes.Equal(again.AckToken, firstPush.AckToken) ||
		!slices.EqualFunc(again.Changes, firstPush.Changes, func(a, b *pb.DocumentChange) bool { return proto.Equal(a, b) }) {
		t.Fatalf("peer lost outstanding delivery: %v vs %v", firstPush, again)
	}

	type change struct {
		stamp   *timestamppb.Timestamp
		deleted bool
	}
	// The log orders each source key. Different keys may reach it in either order.
	want := map[string][]change{
		"a": {{created, false}, {created, true}, {recreated, false}},
		"b": {{both, false}},
		"c": {{both, false}},
	}
	seen := make(map[string]bool)
	var next uint64
	page := again
	for len(want) > 0 {
		if page.OldestOffset != 0 {
			t.Fatalf("unstarted worker did not protect the beginning of history: %d", page.OldestOffset)
		}
		if page.NextOffset != next {
			t.Fatalf("cursor = %d, want %d", page.NextOffset, next)
		}
		if len(page.Changes) == 0 {
			page = watch.receive(t)
			continue
		}
		for i, event := range page.Changes {
			id := event.GetKey().GetId()
			pending := want[id]
			if event.GetKey().GetCollection() != "tickets" || len(pending) == 0 || len(event.GetEventId()) != 32 ||
				seen[string(event.EventId)] || event.Offset != next+uint64(i) ||
				event.Deleted != pending[0].deleted || !proto.Equal(event.UpdateTime, pending[0].stamp) {
				t.Fatalf("unexpected ticket event at cursor %d: %v", next, event)
			}
			seen[string(event.EventId)] = true
			if len(pending) == 1 {
				delete(want, id)
			} else {
				want[id] = pending[1:]
			}
		}
		if next == 0 {
			bad := bytes.Clone(page.AckToken)
			bad[0] ^= 1
			_, err = peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, AckToken: bad}))
			requireCode(t, err, connect.CodeAborted)
			_, err = peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: "other", AckToken: page.AckToken}))
			requireCode(t, err, connect.CodeAborted)
		}
		next += uint64(len(page.Changes))
		for _, client := range []pbconnect.DocumentServiceClient{peer, first} {
			ack, err := client.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, AckToken: page.AckToken}))
			if err != nil || ack.Msg.NextOffset != next {
				t.Fatalf("ACK or duplicate ACK = %v, %v, want cursor %d", ack, err, next)
			}
		}
		if len(want) > 0 {
			page = watch.receive(t)
		}
	}
	// The first token is no longer the most recently acknowledged token.
	_, err = first.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, AckToken: firstPush.AckToken}))
	requireCode(t, err, connect.CodeAborted)
	// A fresh subscription gives an immediate frame even while the worker
	// Group is offline. Check for bogus notices after a quiet interval.
	watch.close()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(500 * time.Millisecond):
	}
	watch = watchTickets(t, ctx, first, false)
	if quiet := watch.receive(t); quiet.NextOffset != next || quiet.EndOffset != next || quiet.OldestOffset != 0 {
		t.Fatalf("uncommitted, duplicate or unenrolled changes: %v", quiet)
	}
}

func TestLiveProjection(t *testing.T) {
	ctx, first := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	waitForTickets(t, ctx, first, "open", "a", "b")
	waitForTickets(t, ctx, first, "hold", "c")
	move := ticket("a", "closed", "completed")
	move.CurrentDocument = &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: true}}
	apply(t, ctx, peer, move, removeTicket("b"))
	patch := ticket("c", "ignored", "patched")
	patch.CurrentDocument = move.CurrentDocument
	patch.GetPut().UpdateMask = &pb.DocumentMask{FieldPaths: []*pb.FieldPath{{Segments: []string{"payload"}}}}
	apply(t, ctx, first, patch)
	waitForTickets(t, ctx, peer, "open")
	waitForTickets(t, ctx, peer, "closed", "a")
	waitForTickets(t, ctx, peer, "hold", "c")
}

func TestLiveBeforeRebuild(t *testing.T) {
	ctx, client := liveClient(t)
	move := ticket("a", "resolved", "repaired")
	move.CurrentDocument = &pb.Precondition{ConditionType: &pb.Precondition_Exists{Exists: true}}
	apply(t, ctx, client, move, removeTicket("c"))
	for _, status := range []string{"closed", "hold"} {
		if docs, count := projectionState(t, ctx, client, status); len(docs) != 1 || count != 1 {
			t.Fatalf("expected a gap with worker stopped for %q, got %v and count %d", status, docs, count)
		}
	}
}

func TestLiveAfterRebuild(t *testing.T) {
	ctx, client := liveClient(t)
	waitForTickets(t, ctx, client, "closed")
	waitForTickets(t, ctx, client, "hold")
	waitForTickets(t, ctx, client, "resolved", "a")
}

// The external Group left five changes outstanding, including the stopped
// worker interval. A sweep must neither acknowledge them nor advance the
// worker cursor. After both Groups finish, the common prefix is reclaimable.
// Five initial events, move + delete, patch, then move + delete during repair.
const caughtUp = 5 + 2 + 1 + 2

func TestLiveCatchUp(t *testing.T) {
	ctx, client := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	const end = caughtUp
	next := uint64(5)
	watch := watchTickets(t, ctx, client, false)
	defer func() { watch.close() }()
	for {
		page := watch.receive(t)
		if page.NextOffset != next || page.EndOffset > end {
			t.Fatalf("unexpected resumed position: %v", page)
		}
		if len(page.Changes) > 0 {
			next += uint64(len(page.Changes))
			ack, err := peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, AckToken: page.AckToken}))
			if err != nil || ack.Msg.NextOffset != next {
				t.Fatalf("catch-up ACK: %v %v", ack, err)
			}
			if next < end {
				continue
			}
		}
		if next == end && page.OldestOffset == end {
			break
		}
		// A retention-only advance does not deliver a new event. Check the
		// current floor on a fresh readiness frame rather than waiting for it.
		if next == end {
			watch.close()
			select {
			case <-ctx.Done():
				t.Fatalf("both groups failed to drain: %v", page)
			case <-time.After(100 * time.Millisecond):
			}
			watch = watchTickets(t, ctx, client, false)
		}
	}
	waitForTickets(t, ctx, peer, "closed")
	waitForTickets(t, ctx, peer, "hold")
	waitForTickets(t, ctx, peer, "resolved", "a")
}

// Force a nonmatching append before the matching one, using the full Group as
// a barrier. The filtered cursor skips only the former. Rebalance must leave
// the replacement worker able to update both covering rows and counts.
func TestLiveFiltered(t *testing.T) {
	ctx, filtered := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_FILTER_URL"))
	_, client := liveClient(t)
	all := watchTickets(t, ctx, client, false)
	defer all.close()
	start := all.receive(t)
	if start.NextOffset != start.EndOffset {
		t.Fatal("unexpected backlog")
	}
	watch := watchTickets(t, ctx, filtered, false)
	defer watch.close()
	if ready := watch.receive(t); ready.NextOffset != start.EndOffset {
		t.Fatal("wrong filtered start")
	}
	note := ticket("outside", "pending", "other collection")
	note.Key.Collection = "notes"
	apply(t, ctx, client, note)
	first := all.receive(t)
	if len(first.Changes) != 1 || first.Changes[0].Key.Collection != "notes" {
		t.Fatal("missing unfiltered notice")
	}
	apply(t, ctx, client, ticket("after", "filtered", "matching collection"))
	for {
		page := watch.receive(t)
		if len(page.Changes) == 0 {
			continue
		}
		if page.NextOffset != start.EndOffset+1 || len(page.Changes) != 1 || page.Changes[0].Key.Collection != "tickets" {
			t.Fatal("filter failed")
		}
		ack, err := filtered.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "flashlight", Consumer: ticketConsumer, AckToken: page.AckToken}))
		if err != nil || ack.Msg.NextOffset != start.EndOffset+2 {
			t.Fatalf("filtered ACK: %v %v", ack, err)
		}
		break
	}
	waitForTickets(t, ctx, client, "filtered", "after")
}

func TestLiveReplayExpiry(t *testing.T) {
	ctx, client := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_REPLAY_URL"))
	ctx = context.WithValue(ctx, replayKey{}, true)
	watch := watchTickets(t, ctx, client, true)
	defer watch.close()
	if page := watch.receive(t); page.NextOffset != 0 {
		t.Fatal("unexpected initial position")
	}
	apply(t, ctx, client, ticket("expires", "pending", ""))
	page := watch.receive(t)
	if len(page.Changes) != 1 {
		t.Fatal("missing change")
	}
	// Cross the two-second replay horizon while the protected audit Group
	// still holds the physical record. Expired work must remain unconfirmed.
	time.Sleep(2200 * time.Millisecond)
	_, err := client.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "replay", Consumer: ticketConsumer, AckToken: page.AckToken}))
	requireCode(t, err, connect.CodeOutOfRange)
	watch.close()
	again := watchTickets(t, ctx, client, false)
	defer again.close()
	if !again.stream.Receive() {
		t.Fatalf("missing replay gap: %v", again.stream.Err())
	}
	gap := again.stream.Msg()
	if !gap.OffsetExpired || gap.NextOffset != 0 || gap.OldestOffset != 1 || len(gap.AckToken) != 0 || len(gap.Changes) != 0 {
		t.Fatalf("unexpected gap: %v", gap)
	}
}

// TestLiveFiltered left the external Group's first delivery unacknowledged
// and advanced the filtered Group independently. The fixture now restarts
// the upstream services and one Flashlight replica before opening this watch.
func TestLiveChangesReopen(t *testing.T) {
	ctx, client := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	want := []*pb.DocumentKey{{Collection: "notes", Id: "outside"}, {Collection: "tickets", Id: "after"}}
	watch := watchTickets(t, ctx, client, false)
	defer func() { watch.close() }()
	next := uint64(caughtUp)
	for len(want) > 0 {
		page := watch.receive(t)
		if page.NextOffset != next || len(page.Changes) == 0 || len(page.Changes) > len(want) {
			t.Fatalf("unexpected pending range after restart: %v", page)
		}
		for _, change := range page.Changes {
			if change.Offset != next || !proto.Equal(change.Key, want[0]) || change.Deleted {
				t.Fatalf("unexpected redelivery at offset %d: %v", next, change)
			}
			want = want[1:]
			next++
		}
		ack, err := peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{
			Namespace: "flashlight", Consumer: ticketConsumer, AckToken: page.AckToken,
		}))
		if err != nil || ack.Msg.NextOffset != next {
			t.Fatalf("cross-replica ACK after restart: %v %v", ack, err)
		}
	}

	// Open and cancel more streams than the 32 slots available on this
	// replica. Every fresh watch must resume from the durable ACK position.
	for range 40 {
		watch.close()
		watch = watchTickets(t, ctx, peer, false)
		if page := watch.receive(t); page.NextOffset != next || page.EndOffset != next {
			t.Fatalf("unexpected cursor after restart and ACK: %v", page)
		}
	}
}
