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
	return &pb.QueryRequest{Collection: "tickets", Index: "by_status", AllowEventual: true,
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
	count, err := client.Count(ctx, connect.NewRequest(&pb.CountRequest{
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
		result, err := client.Get(ctx, connect.NewRequest(&pb.GetRequest{Key: &pb.DocumentKey{Collection: "tickets", Id: id}}))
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

func pullTickets(t *testing.T, ctx context.Context, client pbconnect.DocumentServiceClient, origin bool) *pb.PullChangesResponse {
	t.Helper()
	result, err := client.PullChanges(ctx, connect.NewRequest(&pb.PullChangesRequest{Consumer: ticketConsumer, RequireOrigin: origin}))
	if err != nil {
		t.Fatal(err)
	}
	page := result.Msg
	if page.OffsetExpired || page.OldestOffset > page.NextOffset || page.NextOffset+uint64(len(page.Changes)) > page.EndOffset {
		t.Fatalf("invalid or expired ticket delivery: %v", page)
	}
	return page
}

func TestLiveChanges(t *testing.T) {
	ctx, first := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	a := ticket("a", "open", "initial")
	created := apply(t, ctx, first, a)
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
	_, err := first.Apply(ctx, connect.NewRequest(&pb.ApplyRequest{Batch: []*pb.Operation{ticket("ghost", "open", ""), a}}))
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
	_, err = first.PullChanges(ctx, connect.NewRequest(&pb.PullChangesRequest{Consumer: ticketConsumer, Partition: 1}))
	requireCode(t, err, connect.CodeInvalidArgument)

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
	origin := true
	var quiet time.Time
	for {
		page := pullTickets(t, ctx, first, origin)
		origin = false
		if page.OldestOffset != 0 {
			t.Fatalf("unstarted worker did not protect the beginning of history: %d", page.OldestOffset)
		}
		if page.NextOffset != next {
			t.Fatalf("cursor = %d, want %d", page.NextOffset, next)
		}
		if len(page.Changes) == 0 {
			if len(page.AckToken) != 0 || page.EndOffset != next {
				t.Fatalf("invalid empty delivery: %v", page)
			}
			if len(want) == 0 {
				if quiet.IsZero() {
					quiet = time.Now()
				}
				if time.Since(quiet) >= 500*time.Millisecond {
					return
				}
			}
			select {
			case <-ctx.Done():
				t.Fatalf("missing ticket events %v: %v", want, ctx.Err())
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		if len(page.AckToken) != 32 {
			t.Fatalf("ack token length = %d", len(page.AckToken))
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
			_, err = peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Consumer: ticketConsumer, AckToken: bad}))
			requireCode(t, err, connect.CodeAborted)
			_, err = peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Consumer: "other", AckToken: page.AckToken}))
			requireCode(t, err, connect.CodeAborted)
		}
		again := pullTickets(t, ctx, peer, false)
		if again.NextOffset != next || !bytes.Equal(again.AckToken, page.AckToken) ||
			!slices.EqualFunc(again.Changes, page.Changes, func(a, b *pb.DocumentChange) bool { return proto.Equal(a, b) }) {
			t.Fatalf("outstanding delivery changed on the peer: %v vs %v", page, again)
		}
		next += uint64(len(page.Changes))
		for _, client := range []pbconnect.DocumentServiceClient{peer, first} {
			ack, err := client.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Consumer: ticketConsumer, AckToken: page.AckToken}))
			if err != nil || ack.Msg.NextOffset != next {
				t.Fatalf("ACK or duplicate ACK = %v, %v, want cursor %d", ack, err, next)
			}
		}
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
func TestLiveCatchUp(t *testing.T) {
	ctx, client := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	// Five initial events, move + delete, patch, and move + delete during repair.
	const end = 5 + 2 + 1 + 2
	next := uint64(5)
	for {
		page := pullTickets(t, ctx, client, false)
		if page.NextOffset != next || page.EndOffset > end {
			t.Fatalf("unexpected resumed position: %v", page)
		}
		if len(page.Changes) > 0 {
			next += uint64(len(page.Changes))
			ack, err := peer.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Consumer: ticketConsumer, AckToken: page.AckToken}))
			if err != nil || ack.Msg.NextOffset != next {
				t.Fatalf("catch-up ACK: %v %v", ack, err)
			}
			continue
		}
		if next == end && page.OldestOffset == end {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("both groups failed to drain: %v", page)
		case <-time.After(100 * time.Millisecond):
		}
	}
	waitForTickets(t, ctx, peer, "closed")
	waitForTickets(t, ctx, peer, "hold")
	waitForTickets(t, ctx, peer, "resolved", "a")
}
