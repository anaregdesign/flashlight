package hitchstore

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	cluster "github.com/anaregdesign/hitch/pb/hitch/cluster/v1"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const (
	changeEvents = 32
	changeCredit = 128 << 10
)

type deliveryStream interface {
	Receive() (*hitch.Delivery, error)
	Close() error
}

type messaging interface {
	subscribe(context.Context, hitch.Subscription, *uint64, uint32, uint32) (deliveryStream, error)
	Ack(context.Context, hitch.Subscription, []byte) (uint64, error)
	AckCompleted(context.Context, hitch.Subscription, [][]byte) (uint64, error)
	Inspect(context.Context, hitch.Subscription) (*cluster.InspectResponse, error)
}

// Adapt the SDK's concrete stream without exposing transport types to document.
type hitchMessages struct{ *hitch.Keyspace }

func (h hitchMessages) subscribe(ctx context.Context, sub hitch.Subscription, start *uint64, count, credit uint32) (deliveryStream, error) {
	return h.Subscribe(ctx, sub, start, count, credit)
}

func decodePrimaryKey(key []byte) (document.Key, error) {
	if len(key) < 4 || key[0] != documentPrefix || int(key[1])+2 >= len(key) {
		return document.Key{}, errors.New("invalid primary key")
	}
	cut := int(key[1]) + 2
	k := document.Key{Collection: string(key[2:cut]), ID: string(key[cut:])}
	if !k.Valid() {
		return document.Key{}, errors.New("invalid primary key name")
	}
	return k, nil
}

// The notification and primary mutation share one decision. Delete writes a
// marker with the old update time. Event identity is assigned by Hitch.
func (s *Store) publish(req *kv.ApplyRequest, key document.Key, encoded []byte, t document.UpdateTime, deleted bool) {
	if !s.feed.Includes(key.Collection) {
		return
	}
	body := make([]byte, 9)
	if deleted {
		body[0] = 1
	}
	binary.BigEndian.PutUint64(body[1:], uint64(t))
	req.Publications = append(req.Publications, &kv.Publication{TopicId: s.feed.Topic, Key: encoded, Payload: body})
}

func (s *Store) subscription(sub document.Subscription) (messaging, hitch.Subscription, error) {
	if s.messages == nil || s.feed == nil {
		return nil, hitch.Subscription{}, document.ErrChangeFeedNotReady
	}
	if !document.ValidMessagingName(sub.Consumer) || !document.ValidMessagingName(sub.Group) || sub.Partition >= s.feed.Partitions {
		return nil, hitch.Subscription{}, document.ErrInvalidArgument
	}
	return s.messages, hitch.Subscription{TopicID: s.feed.Topic, Partition: sub.Partition, Group: sub.Group, Consumer: sub.Consumer}, nil
}

// The durable token already carries the ACK fence across replicas. Only the
// stream needs an Inspect to pin its generation across transparent reconnects.
func (s *Store) openStream(ctx context.Context, sub document.Subscription, start *uint64, projection bool) (messaging, hitch.Subscription, deliveryStream, error) {
	m, h, err := s.subscription(sub)
	if err != nil {
		return nil, h, nil, err
	}
	state, err := m.Inspect(ctx, h)
	if err != nil {
		return nil, h, nil, deliveryError(err)
	}
	if !state.GetExists() || len(state.Incarnation) == 0 || state.Partitions != s.feed.Partitions {
		return nil, h, nil, document.ErrChangeFeedNotReady
	}
	h.Generation, h.ClusterIncarnation = state.Generation, state.Incarnation
	count, credit := uint32(changeEvents), uint32(changeCredit)
	if projection {
		p := state.Policy
		if !p.GetProtected() || p.MaxNacks != 0 || len(p.KeyPrefix) > 0 || p.Kind != cluster.EventKind_EVENT_KIND_UNSPECIFIED || state.DeadLetterInfo != nil {
			return nil, h, nil, document.ErrChangeFeedNotReady
		}
		if sub.ClusterIncarnation != "" {
			if sub.ClusterIncarnation != string(state.Incarnation) || sub.Generation != state.Generation || state.Assignment.GetConsumer() != sub.Consumer {
				return nil, h, nil, document.ErrConflict
			}
		} else if state.Assignment != nil || sub.Generation != 0 {
			return nil, h, nil, document.ErrChangeFeedNotReady
		}
		h.MaxInFlight = projectionRanges
		count, credit = projectionEvents, projectionBytes
	}
	stream, err := m.subscribe(ctx, h, start, count, credit)
	if err != nil {
		return nil, h, nil, deliveryError(err)
	}
	return m, h, stream, nil
}

func deliveryError(err error) error {
	if errors.Is(err, hitch.ErrOffsetExpired) {
		return document.ErrOffsetExpired
	}
	switch connect.CodeOf(err) {
	case connect.CodePermissionDenied, connect.CodeUnauthenticated:
		// Retrying cannot repair a mismatched coordinator identity or Group policy.
		return document.ErrChangeFeedNotReady
	case connect.CodeAborted:
		return document.ErrConflict
	case connect.CodeInvalidArgument:
		return document.ErrInvalidArgument
	case connect.CodeInternal, connect.CodeDataLoss, connect.CodeUnknown, connect.CodeUnimplemented:
		// Keep a terminal Hitch RPC failure terminal across both SDKs.
		if connect.IsWireError(err) {
			return err
		}
	}
	return storageError(err)
}

// WatchChanges receives exactly one frame at a time. The SDK owns reconnects.
// A failed send or handler closes the stream without implicitly acknowledging it.
func (s *Store) WatchChanges(ctx context.Context, sub document.Subscription, origin bool, send func(document.Delivery) error) error {
	var start *uint64
	if origin {
		start = new(uint64)
	}
	_, _, stream, err := s.openStream(ctx, sub, start, false)
	if err != nil {
		return err
	}
	defer stream.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := stream.Receive()
		if err != nil && !errors.Is(err, hitch.ErrOffsetExpired) {
			return deliveryError(err)
		}
		frame, err := s.decodeDelivery(sub, d, errors.Is(err, hitch.ErrOffsetExpired), false)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := send(frame); err != nil || frame.Expired {
			return err
		}
	}
}

func (s *Store) decodeDelivery(sub document.Subscription, d *hitch.Delivery, expired, projection bool) (document.Delivery, error) {
	var out document.Delivery
	invalid := errors.New("invalid Hitch document change delivery")
	events, credit := changeEvents, uint32(changeCredit)
	if projection {
		events, credit = projectionEvents, projectionBytes
	}
	if d == nil || d.OutstandingBytes > credit || d.OldestOffset > d.EndOffset || d.NextOffset > d.EndOffset {
		return out, invalid
	}
	if len(d.Events) == 0 && d.OutstandingBytes != 0 {
		return out, invalid
	}
	out.Next, out.Oldest, out.End = d.NextOffset, d.OldestOffset, d.EndOffset
	if expired {
		if d.NextOffset >= d.OldestOffset || len(d.Events) != 0 || len(d.AckToken) != 0 {
			return document.Delivery{}, invalid
		}
		out.Expired = true
		return out, nil
	}
	first := out.Next
	if projection && len(d.Events) > 0 {
		first = d.Events[0].GetOffset()
	}
	if out.Next < out.Oldest || first < out.Next || first > out.End || len(d.Events) > events || uint64(len(d.Events)) > out.End-first || (len(d.Events) > 0 && len(d.AckToken) != 32) || (len(d.Events) == 0 && (len(d.AckToken) != 0 || !projection && out.End != out.Next)) {
		return document.Delivery{}, invalid
	}
	for i, event := range d.Events {
		pub := event.GetPublication()
		body := pub.GetPayload()
		key, e := decodePrimaryKey(pub.GetKey())
		if e != nil || !s.feed.Includes(key.Collection) || pub.GetTopicId() != s.feed.Topic || event.GetChange() != nil || len(event.GetEventId()) != 32 || event.GetOffset() != first+uint64(i) || len(body) != 9 || body[0] > 1 {
			return document.Delivery{}, invalid
		}
		hash := sha256.Sum256(pub.Key)
		updated := document.UpdateTime(binary.BigEndian.Uint64(body[1:]))
		if binary.BigEndian.Uint32(hash[:4])%s.feed.Partitions != sub.Partition || !updated.Valid() {
			return document.Delivery{}, invalid
		}
		out.Changes = append(out.Changes, document.Change{EventID: event.EventId, Offset: event.Offset, Key: key, Updated: updated, Deleted: body[0] == 1})
	}
	out.Token = d.AckToken
	return out, nil
}

func (s *Store) AckChanges(ctx context.Context, sub document.Subscription, token []byte) (uint64, error) {
	if len(token) != 32 {
		return 0, document.ErrInvalidArgument
	}
	m, h, err := s.subscription(sub)
	if err != nil {
		return 0, err
	}
	// The SDK already retries the same ACK token under its operation timeout.
	next, err := m.Ack(ctx, h, token)
	if err != nil {
		return 0, deliveryError(err)
	}
	return next, nil
}
