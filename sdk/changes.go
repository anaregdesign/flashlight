package sdk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
)

// Subscription selects one change partition in the group assigned to the
// client certificate. Use a unique Consumer name per worker. Set RequireOrigin
// only when creating the group to require complete history from offset zero.
// On resume, leave it false to use the group's durable position.
type Subscription struct {
	Consumer      string
	Partition     uint32
	RequireOrigin bool
}

// Change identifies a primary mutation. Use EventID to deduplicate deliveries.
// A delete carries the last live UpdateTime and may share it with a Put.
type Change struct {
	EventID    []byte
	Offset     uint64
	Key        Key
	UpdateTime time.Time
	Deleted    bool
}

// Delivery contains a contiguous partition prefix starting at NextOffset.
// OldestOffset is the first retained offset and EndOffset is exclusive.
type Delivery struct {
	Changes      []Change
	AckToken     []byte
	NextOffset   uint64
	OldestOffset uint64
	EndOffset    uint64
}

// ErrOffsetExpired means the group needs an offset outside retention.
// Reconcile the gap before resuming. No changes have been acknowledged.
var ErrOffsetExpired = errors.New("change offset expired")

// PullChanges returns one bounded delivery without acknowledging it.
// On ErrOffsetExpired the returned offsets describe the gap.
func (c *Client) PullChanges(ctx context.Context, sub Subscription) (Delivery, error) {
	res, err := c.documents.PullChanges(ctx, connect.NewRequest(&pb.PullChangesRequest{
		Consumer: sub.Consumer, Partition: sub.Partition, RequireOrigin: sub.RequireOrigin,
	}))
	if err != nil {
		return Delivery{}, err
	}
	msg := res.Msg
	d := Delivery{NextOffset: msg.NextOffset, OldestOffset: msg.OldestOffset, EndOffset: msg.EndOffset}
	if msg.OffsetExpired {
		return d, fmt.Errorf("%w: next %d, oldest %d", ErrOffsetExpired, d.NextOffset, d.OldestOffset)
	}
	n := uint64(len(msg.Changes))
	if d.NextOffset < d.OldestOffset || d.NextOffset > d.EndOffset || n > d.EndOffset-d.NextOffset ||
		(n == 0) != (len(msg.AckToken) == 0) || (n == 0 && d.NextOffset != d.EndOffset) {
		return Delivery{}, errors.New("inconsistent change delivery")
	}
	for i, wire := range msg.Changes {
		key := fromProtoKey(wire.GetKey())
		if key.Collection == "" || key.ID == "" || len(wire.GetEventId()) == 0 || wire.GetOffset() != d.NextOffset+uint64(i) {
			return Delivery{}, fmt.Errorf("invalid change at position %d", i)
		}
		updated, err := parseMicrosecondTime(wire.GetUpdateTime())
		if err != nil {
			return Delivery{}, fmt.Errorf("invalid change time at position %d: %w", i, err)
		}
		d.Changes = append(d.Changes, Change{
			EventID: wire.EventId, Offset: wire.Offset, Key: key, UpdateTime: updated, Deleted: wire.Deleted,
		})
	}
	d.AckToken = msg.AckToken
	return d, nil
}

// AckChanges confirms the entire nonempty delivery after durable processing.
// Pass the token unchanged with the original consumer and partition.
func (c *Client) AckChanges(ctx context.Context, sub Subscription, token []byte) (uint64, error) {
	res, err := c.documents.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{
		Consumer: sub.Consumer, Partition: sub.Partition, AckToken: token,
	}))
	if err != nil {
		return 0, err
	}
	return res.Msg.NextOffset, nil
}

// Watch polls one partition until cancellation, an RPC or handler error,
// or ErrOffsetExpired. Return nil from handle only after the effect is durable.
// Watch acknowledges a delivery after all handlers succeed. A failed delivery
// or lost acknowledgment may cause redelivery, including of earlier successes.
func (c *Client) Watch(ctx context.Context, sub Subscription, handle func(context.Context, Change) error) error {
	if handle == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("missing change handler"))
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, err := c.PullChanges(ctx, sub)
		if err != nil {
			return err
		}
		sub.RequireOrigin = false
		if len(d.Changes) == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		for _, change := range d.Changes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := handle(ctx, change); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := c.AckChanges(ctx, sub, d.AckToken)
		if err != nil {
			return err
		}
		if next != d.NextOffset+uint64(len(d.Changes)) {
			return errors.New("unexpected acknowledgment offset")
		}
	}
}
