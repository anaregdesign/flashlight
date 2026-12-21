package sdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"strings"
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

// ChangeStream reads one partition. Use a single receiver. Close interrupts
// a pending Receive and any reconnect delay.
type ChangeStream struct {
	ctx        context.Context
	stop       context.CancelFunc
	c          *Database
	sub        Subscription
	wire       *connect.ServerStreamForClient[pb.WatchChangesResponse]
	disconnect context.CancelFunc
}

// WatchChanges opens lazily. An empty frame signals readiness or a
// heartbeat. Acknowledge a nonempty delivery only after durable processing.
func (c *Database) WatchChanges(ctx context.Context, sub Subscription) (*ChangeStream, error) {
	if sub.Consumer == "" || len(sub.Consumer) > 64 || sub.Partition >= 256 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid change subscription"))
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	ctx, stop := context.WithCancel(ctx)
	return &ChangeStream{ctx: ctx, stop: stop, c: c, sub: sub}, nil
}

func (s *ChangeStream) Close() error { s.stop(); return nil }

func (s *ChangeStream) frame() (*pb.WatchChangesResponse, error) {
	var err error
	ctx := s.ctx
	if s.wire == nil {
		ctx, s.disconnect = context.WithCancel(ctx)
	}
	// Bound the handshake and silent half-open connections. Idle streams
	// have lease frames. Do not impose a wall-clock limit on a healthy Watch.
	deadline := time.AfterFunc(40*time.Second, s.disconnect)
	if s.wire == nil {
		s.wire, err = s.c.documents.WatchChanges(ctx, connect.NewRequest(&pb.WatchChangesRequest{Database: s.c.name,
			Consumer: s.sub.Consumer, Partition: s.sub.Partition, RequireOrigin: s.sub.RequireOrigin,
		}))
	}
	if err == nil && !s.wire.Receive() {
		err = s.wire.Err()
		if err == nil {
			err = io.EOF
		}
	}
	if !deadline.Stop() {
		err = context.DeadlineExceeded
	}
	if err != nil {
		s.disconnect()
		if s.wire != nil {
			_ = s.wire.Close()
			s.wire = nil
		}
		return nil, err
	}
	return s.wire.Msg(), nil
}

// Receive resumes an interrupted transport using the server's durable ACK.
// ErrOffsetExpired includes the required and retained offsets. A fenced
// consumer, handler or ACK failure must be handled by the caller.
func (s *ChangeStream) Receive() (Delivery, error) {
	delay := 50 * time.Millisecond
	for {
		if err := s.ctx.Err(); err != nil {
			return Delivery{}, err
		}
		msg, err := s.frame()
		if err == nil {
			d, e := decodeDelivery(msg)
			if e != nil {
				_ = s.Close()
				return d, e
			}
			s.sub.RequireOrigin = false
			return d, nil
		}
		if s.ctx.Err() != nil {
			return Delivery{}, s.ctx.Err()
		}
		if !retryChangeStream(err) {
			_ = s.Close()
			return Delivery{}, err
		}
		select {
		case <-s.ctx.Done():
			return Delivery{}, s.ctx.Err()
		case <-time.After(delay/2 + rand.N(delay/2)):
		}
		delay = min(delay*2, 2*time.Second)
	}
}

// UNAVAILABLE signals a transient interruption such as a draining Server.
// Other explicit RPC statuses are terminal. A transport can report a reset
// partway through a frame as a local CANCELED or wrap the socket error.
func retryChangeStream(err error) bool {
	code := connect.CodeOf(err)
	if code == connect.CodeUnavailable {
		return true
	}
	if connect.IsWireError(err) {
		return false
	}
	if code == connect.CodeCanceled || code == connect.CodeDeadlineExceeded ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "read" || op.Op == "write") {
		return true
	}
	// net/http keeps its HTTP/2 stream error type private. Connect reports
	// a peer reset as a local INTERNAL, as it also does for malformed frames.
	var rpc *connect.Error
	return code == connect.CodeInternal && errors.As(err, &rpc) &&
		strings.HasPrefix(rpc.Message(), "stream error: stream ID ") &&
		strings.HasSuffix(rpc.Message(), "; INTERNAL_ERROR; received from peer")
}

// A handler cannot look up a change whose key the Document API rejects.
func validChangeName(name string, limit int) bool {
	if len(name) == 0 || len(name) > limit {
		return false
	}
	for i := range len(name) {
		c := name[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case c == '.', c == '_', c == '~', c == '-':
		default:
			return false
		}
	}
	return true
}

func decodeDelivery(msg *pb.WatchChangesResponse) (Delivery, error) {
	d := Delivery{NextOffset: msg.NextOffset, OldestOffset: msg.OldestOffset, EndOffset: msg.EndOffset}
	if msg.OffsetExpired {
		if d.NextOffset >= d.OldestOffset || d.OldestOffset > d.EndOffset || len(msg.Changes) != 0 || len(msg.AckToken) != 0 {
			return Delivery{}, errors.New("inconsistent change expiry")
		}
		return d, fmt.Errorf("%w: next %d, oldest %d", ErrOffsetExpired, d.NextOffset, d.OldestOffset)
	}
	n := uint64(len(msg.Changes))
	if d.NextOffset < d.OldestOffset || d.NextOffset > d.EndOffset || n > d.EndOffset-d.NextOffset ||
		n > 32 || (n == 0 && len(msg.AckToken) != 0) || (n != 0 && len(msg.AckToken) != 32) || (n == 0 && d.NextOffset != d.EndOffset) {
		return Delivery{}, errors.New("inconsistent change delivery")
	}
	for i, wire := range msg.Changes {
		key := fromProtoKey(wire.GetKey())
		if !validChangeName(string(key.Collection), 64) || !validChangeName(string(key.ID), 256) || len(wire.GetEventId()) != 32 || wire.GetOffset() != d.NextOffset+uint64(i) {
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
func (c *Database) AckChanges(ctx context.Context, sub Subscription, token []byte) (uint64, error) {
	res, err := c.documents.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Database: c.name,
		Consumer: sub.Consumer, Partition: sub.Partition, AckToken: token,
	}))
	if connect.CodeOf(err) == connect.CodeOutOfRange {
		return 0, errors.Join(ErrOffsetExpired, err)
	}
	if err != nil {
		return 0, err
	}
	return res.Msg.NextOffset, nil
}

// Watch streams one partition until cancellation, a terminal RPC or handler error,
// or ErrOffsetExpired. Return nil from handle only after the effect is durable.
// Watch acknowledges a delivery after all handlers succeed. A failed delivery
// or lost acknowledgment may cause redelivery, including of earlier successes.
// Each ACK has a 20-second timeout or the caller's earlier deadline. An
// ACK error stops Watch even if the server may have committed the ACK.
func (c *Database) Watch(ctx context.Context, sub Subscription, handle func(context.Context, Change) error) error {
	if handle == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("missing change handler"))
	}
	stream, err := c.WatchChanges(ctx, sub)
	if err != nil {
		return err
	}
	defer stream.Close()
	for {
		d, err := stream.Receive()
		if err != nil {
			return err
		}
		if len(d.Changes) == 0 {
			continue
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
		ackCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		next, err := c.AckChanges(ackCtx, sub, d.AckToken)
		cancel()
		if err != nil {
			return err
		}
		// On a retried ACK, Hitch can already have advanced over later
		// nonmatches of this Group's immutable selector.
		if next < d.NextOffset+uint64(len(d.Changes)) {
			return errors.New("unexpected acknowledgment offset")
		}
	}
}
