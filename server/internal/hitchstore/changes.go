package hitchstore

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type messaging interface {
	Subscribe(context.Context, hitch.Subscription, *uint64, uint32, uint32) (*hitch.Delivery, error)
	Ack(context.Context, hitch.Subscription, []byte) (uint64, error)
}

var _ messaging = (*hitch.Keyspace)(nil)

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
	m, ok := s.space.(messaging)
	if !ok || s.feed == nil {
		return nil, hitch.Subscription{}, document.ErrIndexNotReady
	}
	if !document.ValidMessagingName(sub.Consumer) || !document.ValidMessagingName(sub.Group) || sub.Partition >= s.feed.Partitions {
		return nil, hitch.Subscription{}, document.ErrInvalidArgument
	}
	return m, hitch.Subscription{TopicID: s.feed.Topic, Partition: sub.Partition, Group: sub.Group, Consumer: sub.Consumer}, nil
}

// A relay append can invalidate the partition revision between Subscribe
// or Ack and its proposal. Hitch also refreshes routes on stale leaders.
// Repeat only the same consumer request or the exact same ACK token. This
// helper must never submit a document mutation or re-run an effect.
func retryDelivery[T any](ctx context.Context, call func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		value, err := call()
		code := connect.CodeOf(err)
		if attempt >= 2 || (code != connect.CodeUnavailable && code != connect.CodeFailedPrecondition) {
			return value, err
		}
		select {
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		case <-time.After((20 * time.Millisecond) << attempt):
		}
	}
}

func deliveryError(err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeAborted:
		return document.ErrConflict
	case connect.CodeInvalidArgument:
		return document.ErrInvalidArgument
	}
	return storageError(err)
}

func (s *Store) PullChanges(ctx context.Context, sub document.Subscription, origin bool) (document.Delivery, error) {
	var out document.Delivery
	m, h, err := s.subscription(sub)
	if err != nil {
		return out, err
	}
	var start *uint64
	if origin {
		start = new(uint64)
	}
	d, err := retryDelivery(ctx, func() (*hitch.Delivery, error) {
		return m.Subscribe(ctx, h, start, 32, 128<<10)
	})
	if err != nil && !errors.Is(err, hitch.ErrOffsetExpired) {
		return out, deliveryError(err)
	}
	invalid := errors.New("invalid Hitch document change delivery")
	if d == nil || d.OldestOffset > d.EndOffset || d.NextOffset > d.EndOffset {
		return out, invalid
	}
	out.Next, out.Oldest, out.End = d.NextOffset, d.OldestOffset, d.EndOffset
	if errors.Is(err, hitch.ErrOffsetExpired) {
		if d.NextOffset >= d.OldestOffset || len(d.Events) != 0 || len(d.AckToken) != 0 {
			return document.Delivery{}, invalid
		}
		out.Expired = true
		return out, nil
	}
	if out.Next < out.Oldest || len(d.Events) > 32 || uint64(len(d.Events)) > out.End-out.Next || (len(d.Events) > 0 && len(d.AckToken) != 32) || (len(d.Events) == 0 && (len(d.AckToken) != 0 || out.End != out.Next)) {
		return document.Delivery{}, invalid
	}
	for i, event := range d.Events {
		pub := event.GetPublication()
		body := pub.GetPayload()
		key, e := decodePrimaryKey(pub.GetKey())
		if e != nil || !s.feed.Includes(key.Collection) || pub.GetTopicId() != s.feed.Topic || event.GetChange() != nil || len(event.GetEventId()) != 32 || event.GetOffset() != out.Next+uint64(i) || len(body) != 9 || body[0] > 1 {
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
	next, err := retryDelivery(ctx, func() (uint64, error) {
		return m.Ack(ctx, h, token)
	})
	if err != nil {
		return 0, deliveryError(err)
	}
	return next, nil
}
