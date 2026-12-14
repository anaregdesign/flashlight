package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
	cluster "github.com/anaregdesign/hitch/pb/hitch/cluster/v1"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type feedSpace struct {
	*hitchtest.Space
	page          *hitch.Delivery
	readErr       error
	last          *kv.ApplyRequest
	unknown       bool
	applied, acks int
	origin        bool
}

func (s *feedSpace) Apply(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
	s.last = req
	s.applied++
	r, err := s.Space.Apply(ctx, req)
	if s.unknown && err == nil {
		return nil, hitch.ErrUnknownCommit
	}
	return r, err
}
func (s *feedSpace) Subscribe(_ context.Context, sub hitch.Subscription, start *uint64, size, budget uint32) (*hitch.Delivery, error) {
	if sub.TopicID != "changes" || size != 32 || budget != 128<<10 {
		return nil, errors.New("unexpected pull")
	}
	s.origin = start != nil && *start == 0
	return s.page, s.readErr
}
func (s *feedSpace) Ack(_ context.Context, sub hitch.Subscription, token []byte) (uint64, error) {
	if !bytes.Equal(token, s.page.AckToken) || sub.Group != document.ProjectionGroup {
		return 0, errors.New("wrong acknowledgment")
	}
	s.acks++
	return s.page.NextOffset + uint64(len(s.page.Events)), nil
}

func feedFixture(t *testing.T) (*feedSpace, *Store, document.Subscription) {
	t.Helper()
	space, _ := projectionFixture(t)
	f := &feedSpace{Space: space}
	s := openFixture(t, f)
	op := putOrder("a", "open", "payload")
	projectionWrite(t, s, op)
	if len(f.last.Publications) != 1 || len(f.last.Mutations) != 1 || !bytes.Equal(f.last.Publications[0].Key, f.last.Mutations[0].Key) {
		t.Fatal("publication must share the primary mutation")
	}
	pub := f.last.Publications[0]
	f.page = &hitch.Delivery{EndOffset: 2, AckToken: bytes.Repeat([]byte{5}, 32), Events: []*cluster.TopicEvent{
		{EventId: bytes.Repeat([]byte{1}, 32), Publication: pub},
		{EventId: bytes.Repeat([]byte{2}, 32), Publication: pub, Offset: 1},
	}}
	return f, s, document.Subscription{Group: document.ProjectionGroup, Consumer: "worker"}
}

func TestProjectionLostReplyAndRedelivery(t *testing.T) {
	f, s, sub := feedFixture(t)
	d, err := s.PullChanges(t.Context(), sub, true)
	if err != nil || !f.origin || len(d.Changes) != 2 {
		t.Fatalf("initial pull: %v %v", d, err)
	}
	f.unknown = true
	if err := s.projectDelivery(t.Context(), sub, d); !errors.Is(err, document.ErrUnknownCommit) || f.acks != 0 || len(f.last.Publications) != 0 {
		t.Fatalf("unknown projection must not ACK or publish: %v", err)
	}
	checkProjection(t, s, "open", 1)
	f.unknown = false
	before := f.applied
	peer := openFixture(t, f)
	if err := peer.projectDelivery(t.Context(), sub, d); err != nil || f.acks != 1 || f.applied != before+1 {
		t.Fatalf("redelivery: %v, acks=%d, applies=%d", err, f.acks, f.applied-before)
	}
	checkProjection(t, peer, "open", 1)
}

func TestRejectInvalidDeliveryWithoutAck(t *testing.T) {
	for name, corrupt := range map[string]func(*hitch.Delivery){
		"cdc": func(d *hitch.Delivery) { d.Events[1].Change = &kv.Mutation{} },
		"gap": func(d *hitch.Delivery) { d.Events[1].Offset++ },
		"unregistered": func(d *hitch.Delivery) {
			d.Events[0].Publication.Key = storageKey(document.Key{Collection: "secrets", ID: "a"})
		},
		"wrong topic":   func(d *hitch.Delivery) { d.Events[0].Publication.TopicId = "other" },
		"malformed":     func(d *hitch.Delivery) { d.Events[0].Publication.Payload[0] = 3 },
		"missing token": func(d *hitch.Delivery) { d.AckToken = nil },
		"incomplete":    func(d *hitch.Delivery) { d.Events = nil; d.AckToken = nil },
		"empty event":   func(d *hitch.Delivery) { d.Events[1] = nil },
	} {
		t.Run(name, func(t *testing.T) {
			f, s, sub := feedFixture(t)
			corrupt(f.page)
			if d, err := s.PullChanges(t.Context(), sub, false); err == nil || len(d.Changes) != 0 || len(d.Token) != 0 || f.acks != 0 {
				t.Fatalf("invalid page %v, %v", d, err)
			}
		})
	}
}

func TestProjectionStopsOnExpiredOffset(t *testing.T) {
	f, s, sub := feedFixture(t)
	f.page = &hitch.Delivery{NextOffset: 3, OldestOffset: 4, EndOffset: 5}
	f.readErr = hitch.ErrOffsetExpired
	d, err := s.PullChanges(t.Context(), sub, false)
	if err != nil || !d.Expired || d.Next != 3 || d.Oldest != 4 || d.End != 5 || f.origin {
		t.Fatalf("expired cursor: %v %v", d, err)
	}
	if s.RunProjection(t.Context(), sub) == nil || f.acks != 0 {
		t.Fatal("must stop without advancing the cursor")
	}
}

func TestDeliveryRetriesOnlyTransientControlErrors(t *testing.T) {
	transient := connect.NewError(connect.CodeUnavailable, errors.New("messaging revision changed"))
	fenced := connect.NewError(connect.CodeAborted, errors.New("stale messaging owner"))
	for _, tc := range []struct {
		fail  error
		calls int
	}{
		{transient, 3}, {fenced, 1}, {hitch.ErrOffsetExpired, 1}, {hitch.ErrUnknownCommit, 1},
	} {
		calls := 0
		_, err := retryDelivery(t.Context(), func() (uint64, error) { calls++; return 0, tc.fail })
		if err != tc.fail || calls != tc.calls {
			t.Fatalf("calls for %v = %d, %v", tc.fail, calls, err)
		}
	}
	calls := 0
	next, err := retryDelivery(t.Context(), func() (uint64, error) {
		calls++
		if calls == 1 {
			return 0, transient
		}
		return 42, nil
	})
	if err != nil || next != 42 || calls != 2 {
		t.Fatalf("cursor after retry: %d, %d, %v", next, calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = retryDelivery(ctx, func() (uint64, error) { cancel(); return 0, transient })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
