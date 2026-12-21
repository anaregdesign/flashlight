package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

func (h *handler) Count(ctx context.Context, req *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
	q, err := fromQuery(&pb.QueryRequest{Collection: req.Msg.Collection, Index: req.Msg.Index, EqualPrefix: req.Msg.Tuple})
	if err != nil {
		return nil, rpcError(err)
	}
	n, err := service.Count(ctx, q)
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.CountResponse{Count: n}), nil
}

type groupKey struct{}

// WithGroup binds the authorized Group, overriding any parent request.
func WithGroup(ctx context.Context, group string) context.Context {
	return context.WithValue(ctx, groupKey{}, group)
}

func subscription(ctx context.Context, consumer string, partition uint32) (document.Subscription, error) {
	group, _ := ctx.Value(groupKey{}).(string)
	if group == "" || group == document.ProjectionGroup {
		return document.Subscription{}, connect.NewError(connect.CodePermissionDenied, errors.New("no change group assigned to this client"))
	}
	return document.Subscription{Group: group, Consumer: consumer, Partition: partition}, nil
}

func (h *handler) WatchChanges(ctx context.Context, req *connect.Request[pb.WatchChangesRequest], stream *connect.ServerStream[pb.WatchChangesResponse]) error {
	return h.watch(ctx, req, stream.Send)
}

func (h *handler) watch(ctx context.Context, req *connect.Request[pb.WatchChangesRequest], send func(*pb.WatchChangesResponse) error) error {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return resolveErr
	}
	sub, err := subscription(ctx, req.Msg.Consumer, req.Msg.Partition)
	if err != nil {
		return err
	}
	var sendErr error
	err = service.WatchChanges(ctx, sub, req.Msg.RequireOrigin, func(d document.Delivery) error {
		out := &pb.WatchChangesResponse{AckToken: d.Token, NextOffset: d.Next, OldestOffset: d.Oldest, EndOffset: d.End, OffsetExpired: d.Expired}
		for _, e := range d.Changes {
			out.Changes = append(out.Changes, &pb.DocumentChange{Key: &pb.DocumentKey{Collection: e.Key.Collection, Id: e.Key.ID}, EventId: e.EventID, Offset: e.Offset, Deleted: e.Deleted, UpdateTime: e.Updated.Proto()})
		}
		sendErr = send(out)
		return sendErr
	})
	if err != nil && sendErr == nil {
		// Draining cancels the handler while its client may still be live.
		if errors.Is(ctx.Err(), context.Canceled) {
			return connect.NewError(connect.CodeUnavailable, errors.New("watch interrupted"))
		}
		return rpcError(err)
	}
	return sendErr
}

func (h *handler) AckChanges(ctx context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
	sub, err := subscription(ctx, req.Msg.Consumer, req.Msg.Partition)
	if err != nil {
		return nil, err
	}
	next, err := service.AckChanges(ctx, sub, req.Msg.AckToken)
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.AckChangesResponse{NextOffset: next}), nil
}
