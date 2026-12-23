package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

type feedSpace struct {
	*hitchtest.Space
	page                    *hitch.Delivery
	readErr, ackErr         error
	last                    *hitch.ApplyRequest
	unknownAt               int
	applied, acks           int
	origin                  bool
	opens, closes, receives int
	inspects                int
	openTimes, emptyTimes   []time.Time
	projectionCredit        uint32
	receive                 func() (*hitch.Delivery, error)
	onAck                   func()
	onApply                 func()
	ctx                     context.Context
	sent                    bool
	state                   *hitch.ClusterInspectResponse
	ackMany                 func([][]byte) (uint64, error)
}

func (s *feedSpace) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	s.last = req
	s.applied++
	r, err := s.Space.Apply(ctx, req)
	if s.onApply != nil {
		s.onApply()
	}
	if s.applied == s.unknownAt && err == nil {
		return nil, hitch.ErrUnknownCommit
	}
	return r, err
}

func (s *feedSpace) Inspect(context.Context, hitch.Subscription) (*hitch.ClusterInspectResponse, error) {
	s.inspects++
	if s.state != nil {
		return s.state, nil
	}
	return &hitch.ClusterInspectResponse{RoutingRevision: 1, Exists: true, Partitions: 1, Incarnation: []byte("cluster"), Policy: &hitch.ClusterSubscriptionPolicy{Protected: true}}, nil
}

func (s *feedSpace) AckCompleted(ctx context.Context, h hitch.Subscription, tokens [][]byte) (uint64, error) {
	if s.ackMany != nil {
		return s.ackMany(tokens)
	}
	if len(tokens) != 1 {
		return 0, errors.New("unexpected range count")
	}
	return s.Ack(ctx, h, tokens[0])
}
func (s *feedSpace) subscribe(ctx context.Context, sub hitch.Subscription, start *uint64, size, budget uint32) (deliveryStream, error) {
	s.ctx, s.sent = ctx, false
	projectionCredit := s.projectionCredit
	if projectionCredit == 0 {
		projectionCredit = 64
	}
	if sub.TopicID != "changes" || !(size == 32 && budget == 128<<10 && sub.MaxInFlight == 0 || size == projectionCredit && budget == 256<<10 && sub.MaxInFlight == 1) {
		return nil, errors.New("unexpected subscription")
	}
	if s.opens != s.closes {
		return nil, errors.New("opened before closing previous stream")
	}
	s.opens++
	s.openTimes = append(s.openTimes, time.Now())
	s.origin = start != nil && *start == 0
	return s, nil
}

func (s *feedSpace) Receive() (*hitch.Delivery, error) {
	if s.sent {
		<-s.ctx.Done()
		return nil, s.ctx.Err()
	}
	s.sent = true
	s.receives++
	if s.receive != nil {
		d, err := s.receive()
		if errors.Is(err, context.DeadlineExceeded) {
			s.emptyTimes = append(s.emptyTimes, time.Now())
		}
		s.sent = s.ackMany == nil && d != nil && len(d.Events) > 0
		return d, err
	}
	return s.page, s.readErr
}

func (s *feedSpace) Close() error {
	s.closes++
	return nil
}

func (s *feedSpace) Ack(_ context.Context, sub hitch.Subscription, token []byte) (uint64, error) {
	if !bytes.Equal(token, s.page.AckToken) || sub.Group != document.ProjectionGroup {
		return 0, errors.New("wrong acknowledgment")
	}
	s.acks++
	if s.ackErr != nil {
		return 0, s.ackErr
	}
	if s.onAck != nil {
		s.onAck()
	}
	return s.page.NextOffset + uint64(len(s.page.Events)), nil
}

func setDeliveryCredit(d *hitch.Delivery) {
	d.OutstandingBytes = 0
	for _, e := range d.Events {
		d.OutstandingBytes += uint32(proto.Size(e))
	}
}

func feedFixture(t *testing.T) (*feedSpace, *Store, document.Subscription) {
	t.Helper()
	space, _ := projectionFixture(t)
	f := &feedSpace{Space: space}
	s := openFixture(t, f)
	s.messages = f
	op := putOrder("a", "open", "payload")
	projectionWrite(t, s, op)
	if len(f.last.Publications) != 1 || len(f.last.Mutations) != 1 || !bytes.Equal(f.last.Publications[0].Key, f.last.Mutations[0].Key) {
		t.Fatal("publication must share the primary mutation")
	}
	pub := f.last.Publications[0]
	f.page = &hitch.Delivery{EndOffset: 2, AckToken: bytes.Repeat([]byte{5}, 32), Events: []*hitch.ClusterTopicEvent{
		{EventId: bytes.Repeat([]byte{1}, 32), Publication: pub},
		{EventId: bytes.Repeat([]byte{2}, 32), Publication: pub, Offset: 1},
	}}
	setDeliveryCredit(f.page)
	return f, s, document.Subscription{Group: document.ProjectionGroup, Consumer: "worker"}
}

func TestProjectionLostReplyAndRedelivery(t *testing.T) {
	f, s, sub := feedFixture(t)
	// The first two events share a key. All distinct keys commit once, but the reply is lost.
	for i, id := range []string{"b", "c"} {
		projectionWrite(t, s, putOrder(id, "open", "payload"))
		f.page.Events = append(f.page.Events, &hitch.ClusterTopicEvent{
			EventId: bytes.Repeat([]byte{byte(3 + i)}, 32), Publication: f.last.Publications[0], Offset: f.page.EndOffset,
		})
		f.page.EndOffset++
	}
	setDeliveryCredit(f.page)
	f.unknownAt = f.applied + 1
	if err := s.runProjection(t.Context(), sub); !errors.Is(err, document.ErrUnknownCommit) ||
		f.acks != 0 || len(f.last.Publications) != 0 || f.receives != 1 || f.closes != 1 {
		t.Fatalf("unknown projection must stop without ACK or publication: %v", err)
	}
	checkProjection(t, s, "open", 3)
	before := f.applied
	peer := openFixture(t, f)
	peer.messages = f
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.onAck = cancel
	if err := peer.runProjection(ctx, sub); err != nil || f.acks != 1 || f.applied != before+1 || f.closes != 2 {
		t.Fatalf("redelivery: %v, acks=%d, applies=%d", err, f.acks, f.applied-before)
	}
	checkProjection(t, peer, "open", 3)
}

func TestRejectInvalidDeliveryWithoutAck(t *testing.T) {
	for name, corrupt := range map[string]func(*hitch.Delivery){
		"cdc": func(d *hitch.Delivery) { d.Events[1].Change = &hitch.Mutation{} },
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
			setDeliveryCredit(f.page)
			err := s.WatchChanges(t.Context(), sub, false, func(document.Delivery) error {
				t.Fatal("invalid page escaped validation")
				return nil
			})
			if err == nil || f.acks != 0 || f.closes != 1 {
				t.Fatalf("invalid frame: %v, ACKs %d, closes %d", err, f.acks, f.closes)
			}
		})
	}
}

func TestProjectionStopsOnDeniedFeed(t *testing.T) {
	for _, step := range []string{"subscribe", "ack"} {
		t.Run(step, func(t *testing.T) {
			f, s, sub := feedFixture(t)
			wantAcks := 0
			if step == "subscribe" {
				f.readErr = hitch.ErrPermissionDenied
			} else {
				f.ackErr = hitch.ErrUnauthenticated
				wantAcks = 1
			}
			f.receive = func() (*hitch.Delivery, error) {
				if f.receives > 1 {
					t.Fatal("retried a permanent policy failure")
				}
				return f.page, f.readErr
			}
			err := s.runProjection(t.Context(), sub)
			if !errors.Is(err, document.ErrChangeFeedNotReady) || f.acks != wantAcks || f.opens != 1 || f.closes != 1 {
				t.Fatalf("worker: %v, ACKs=%d opens=%d closes=%d", err, f.acks, f.opens, f.closes)
			}
		})
	}
}

func TestWatchPreservesTerminalHitchFailure(t *testing.T) {
	f, s, sub := feedFixture(t)
	f.readErr = connect.NewWireError(connect.CodeInternal, errors.New("broken partition"))
	err := s.WatchChanges(t.Context(), sub, false, func(document.Delivery) error {
		t.Fatal("unexpected delivery")
		return nil
	})
	if err != f.readErr || f.acks != 0 || f.closes != 1 {
		t.Fatalf("watch: %v, ACKs=%d closes=%d", err, f.acks, f.closes)
	}
}

func TestProjectionStopsOnExpiredOffset(t *testing.T) {
	f, s, sub := feedFixture(t)
	f.page = &hitch.Delivery{NextOffset: 3, OldestOffset: 4, EndOffset: 5}
	f.readErr = hitch.ErrOffsetExpired
	var d document.Delivery
	err := s.WatchChanges(t.Context(), sub, false, func(got document.Delivery) error {
		d = got
		return nil
	})
	if err != nil || !d.Expired || d.Next != 3 || d.Oldest != 4 || d.End != 5 || f.origin || f.receives != 1 || f.closes != 1 {
		t.Fatalf("expired cursor: %v %v", d, err)
	}
	if s.runProjection(t.Context(), sub) == nil || f.acks != 0 {
		t.Fatal("must stop without advancing the cursor")
	}
}

func TestWatchBackpressureAndFailedSend(t *testing.T) {
	f, s, sub := feedFixture(t)
	f.receive = func() (*hitch.Delivery, error) {
		switch f.receives {
		case 1, 2:
			return &hitch.Delivery{}, nil // readiness and lease heartbeat
		case 3:
			return f.page, nil
		default:
			t.Fatal("read past blocked or failed send")
			return nil, nil
		}
	}
	failure := errors.New("client disconnected")
	sent := 0
	err := s.WatchChanges(t.Context(), sub, true, func(d document.Delivery) error {
		sent++
		if f.receives != sent || f.closes != 0 {
			t.Fatal("read ahead or closed before send")
		}
		if sent < 3 {
			if len(d.Changes) != 0 || len(d.Token) != 0 {
				t.Fatal("invalid heartbeat")
			}
			return nil
		}
		if len(d.Changes) != 2 || !bytes.Equal(d.Token, f.page.AckToken) {
			t.Fatalf("delivery: %v", d)
		}
		return failure
	})
	if err != failure || !f.origin || sent != 3 || f.acks != 0 || f.closes != 1 {
		t.Fatalf("watch: %v, sent=%d, ACKs=%d, closes=%d", err, sent, f.acks, f.closes)
	}
}

func TestWorkerReconnectsAfterFencingWithoutAcknowledgingHeartbeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f.onAck = cancel
		f.receive = func() (*hitch.Delivery, error) {
			switch f.receives {
			case 1:
				return &hitch.Delivery{}, nil
			case 2:
				return nil, connect.NewError(connect.CodeAborted, errors.New("lease ended"))
			case 3:
				if f.opens != 2 || f.closes != 1 || f.acks != 0 || f.origin {
					t.Fatal("failed stream was not released before reconnect")
				}
				return f.page, nil
			default:
				t.Fatal("receive after cancellation")
				return nil, nil
			}
		}
		if err := s.runProjection(ctx, sub); err != nil || f.acks != 1 || f.closes != 2 {
			t.Fatalf("worker: %v, ACKs=%d closes=%d", err, f.acks, f.closes)
		}
		checkProjection(t, s, "open", 1)
	})
}

// Fit two events to a known size using opaque fields, including each
// field's tag and three-byte length in the charge.
func sizeDelivery(t *testing.T, d *hitch.Delivery, total int) {
	t.Helper()
	for i, size := range []int{32768, total - 32768} {
		e := d.Events[i]
		tag := protowire.AppendTag(nil, 50000, protowire.BytesType)
		raw := protowire.AppendBytes(tag, make([]byte, size-proto.Size(e)-len(tag)-3))
		e.ProtoReflect().SetUnknown(raw)
		if proto.Size(e) != size {
			t.Fatalf("event size %d, want %d", proto.Size(e), size)
		}
	}
	setDeliveryCredit(d)
}

func TestEncodedDeliveryCredit(t *testing.T) {
	for _, projection := range []bool{false, true} {
		limit := changeCredit
		path := "watch"
		if projection {
			limit = projectionBytes
			path = "worker"
		}
		t.Run(path, func(t *testing.T) {
			for _, tc := range []struct {
				name             string
				actual, declared int
			}{
				{"exact", limit, limit}, {"underreported", limit + 1, 1}, {"missing", limit, 0}, {"overreported", limit - 1, limit}, {"over-budget", limit + 1, limit + 1},
			} {
				t.Run(tc.name, func(t *testing.T) {
					f, s, sub := feedFixture(t)
					sizeDelivery(t, f.page, tc.actual)
					f.page.OutstandingBytes = uint32(tc.declared)
					before := f.applied
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					sent := 0
					var err error
					if projection {
						f.onAck = cancel
						err = s.runProjection(ctx, sub)
					} else {
						stop := errors.New("sent")
						err = s.WatchChanges(ctx, sub, false, func(document.Delivery) error { sent++; return stop })
						if errors.Is(err, stop) {
							err = nil
						}
					}
					if tc.name == "exact" {
						if err != nil || sent+f.acks != 1 {
							t.Fatalf("exact credit: %v sends=%d ACKs=%d", err, sent, f.acks)
						}
					} else if err == nil || sent+f.acks != 0 || f.applied != before {
						t.Fatalf("invalid credit: %v sends=%d ACKs=%d writes=%d", err, sent, f.acks, f.applied-before)
					}
				})
			}
		})
	}
}
