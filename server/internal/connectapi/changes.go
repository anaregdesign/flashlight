package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

func (h *handler) Count(ctx context.Context, req *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error) {
	q, err := fromQuery(&pb.QueryRequest{Collection: req.Msg.Collection, Index: req.Msg.Index, EqualPrefix: req.Msg.Tuple})
	if err != nil {
		return nil, rpcError(err)
	}
	n, err := h.service.Count(ctx, q)
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.CountResponse{Count: n}), nil
}

func subscription(ctx context.Context, consumer string, partition uint32) (document.Subscription, error) {
	group := httpserver.ChangeGroup(ctx)
	if group == "" || group == document.ProjectionGroup {
		return document.Subscription{}, connect.NewError(connect.CodePermissionDenied, errors.New("no change group assigned to this client"))
	}
	return document.Subscription{Group: group, Consumer: consumer, Partition: partition}, nil
}

func (h *handler) PullChanges(ctx context.Context, req *connect.Request[pb.PullChangesRequest]) (*connect.Response[pb.PullChangesResponse], error) {
	sub, err := subscription(ctx, req.Msg.Consumer, req.Msg.Partition)
	if err != nil {
		return nil, err
	}
	d, err := h.service.PullChanges(ctx, sub, req.Msg.RequireOrigin)
	if err != nil {
		return nil, rpcError(err)
	}
	out := &pb.PullChangesResponse{AckToken: d.Token, NextOffset: d.Next, OldestOffset: d.Oldest, EndOffset: d.End, OffsetExpired: d.Expired}
	for _, e := range d.Changes {
		out.Changes = append(out.Changes, &pb.DocumentChange{Key: &pb.DocumentKey{Collection: e.Key.Collection, Id: e.Key.ID}, EventId: e.EventID, Offset: e.Offset, Deleted: e.Deleted, UpdateTime: e.Updated.Proto()})
	}
	return connect.NewResponse(out), nil
}

func (h *handler) AckChanges(ctx context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	sub, err := subscription(ctx, req.Msg.Consumer, req.Msg.Partition)
	if err != nil {
		return nil, err
	}
	next, err := h.service.AckChanges(ctx, sub, req.Msg.AckToken)
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.AckChangesResponse{NextOffset: next}), nil
}
