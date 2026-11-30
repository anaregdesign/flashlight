package connectapi

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type handler struct {
	service *document.Service
}

func NewHandler(service *document.Service, interceptors ...connect.Interceptor) (string, http.Handler) {
	return flashlightv1connect.NewDocumentServiceHandler(&handler{service: service},
		connect.WithReadMaxBytes(MaxMessageBytes),
		connect.WithSendMaxBytes(MaxMessageBytes),
		connect.WithInterceptors(interceptors...),
		connect.WithCodec(strictJSONCodec{name: "json"}),
		connect.WithCodec(strictJSONCodec{name: "json; charset=utf-8"}),
	)
}

func (h *handler) Get(ctx context.Context, req *connect.Request[flashlightv1.GetRequest]) (*connect.Response[flashlightv1.GetResponse], error) {
	mask, err := readMask(req.Msg.GetMask(), false)
	if err != nil {
		return nil, rpcError(err)
	}
	doc, err := h.service.Get(ctx, fromKey(req.Msg.GetKey()))
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&flashlightv1.GetResponse{Document: readDocument(doc, mask)}), nil
}

func (h *handler) List(ctx context.Context, req *connect.Request[flashlightv1.ListRequest]) (*connect.Response[flashlightv1.ListResponse], error) {
	msg := req.Msg
	mask, err := readMask(msg.GetMask(), false)
	if err != nil {
		return nil, rpcError(err)
	}
	builder := pageBuilder{mask: mask, json: usesProtoJSON(req.Header())}
	page, err := h.service.List(ctx, msg.GetCollection(), msg.GetPageToken(), msg.GetPageSize(), builder.budget())
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ListResponse{
		Documents:     builder.kept(page),
		NextPageToken: page.NextToken,
	}
	return connect.NewResponse(response), nil
}

func (h *handler) Apply(ctx context.Context, req *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
	if len(req.Msg.ProtoReflect().GetUnknown()) != 0 {
		return nil, rpcError(document.ErrInvalidArgument)
	}
	changes := req.Msg.GetOperations()
	if len(changes) > document.MaxOperations {
		return nil, rpcError(document.ErrResourceLimit)
	}
	operations := make([]document.Operation, len(changes))
	for i, change := range changes {
		op, err := fromOperation(change)
		if err != nil {
			return nil, rpcError(err)
		}
		operations[i] = op
	}

	updateTimes, err := h.service.Apply(ctx, operations)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ApplyResponse{UpdateTimes: make([]*timestamppb.Timestamp, len(updateTimes))}
	for i := range updateTimes {
		response.UpdateTimes[i] = updateTimes[i].Proto()
	}
	return connect.NewResponse(response), nil
}

func fromKey(key *flashlightv1.DocumentKey) document.Key {
	return document.Key{Collection: key.GetCollection(), ID: key.GetId()}
}

func fromOperation(operation *flashlightv1.Operation) (document.Operation, error) {
	if operation == nil || len(operation.ProtoReflect().GetUnknown()) != 0 {
		return document.Operation{}, document.ErrInvalidArgument
	}
	op := document.Operation{Key: fromKey(operation.GetKey())}
	var current *flashlightv1.Precondition
	switch change := operation.GetChange().(type) {
	case *flashlightv1.Operation_Put:
		if change.Put == nil || len(change.Put.ProtoReflect().GetUnknown()) != 0 {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Put
		op.Body = change.Put.GetBody()
		current = change.Put.GetCurrentDocument()
		mask, err := readMask(change.Put.GetUpdateMask(), false)
		if err != nil {
			return document.Operation{}, err
		}
		op.UpdateMask = mask
	case *flashlightv1.Operation_Delete:
		if change.Delete == nil || len(change.Delete.ProtoReflect().GetUnknown()) != 0 {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Delete
		current = change.Delete.GetCurrentDocument()
	case *flashlightv1.Operation_Check:
		if change.Check == nil || len(change.Check.ProtoReflect().GetUnknown()) != 0 {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Check
		current = change.Check.GetCurrentDocument()
		if current == nil {
			return document.Operation{}, document.ErrInvalidArgument
		}
	default:
		return document.Operation{}, document.ErrInvalidArgument
	}
	var err error
	op.Precondition, err = fromPrecondition(current)
	return op, err
}

func fromPrecondition(current *flashlightv1.Precondition) (*document.Precondition, error) {
	if current == nil {
		return nil, nil
	}
	if len(current.ProtoReflect().GetUnknown()) != 0 {
		return nil, document.ErrInvalidArgument
	}
	switch condition := current.GetConditionType().(type) {
	case *flashlightv1.Precondition_Exists:
		return &document.Precondition{Kind: document.ExistsCondition, Exists: condition.Exists}, nil
	case *flashlightv1.Precondition_UpdateTime:
		updateTime, err := document.ParseUpdateTime(condition.UpdateTime)
		if err != nil {
			return nil, err
		}
		return &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: updateTime}, nil
	default:
		return nil, document.ErrInvalidArgument
	}
}

func rpcError(err error) *connect.Error {
	switch {
	case errors.Is(err, document.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, document.ErrIndexNotReady):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, document.ErrResourceLimit):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, document.ErrAlreadyExists):
		return connect.NewError(connect.CodeAlreadyExists, document.ErrAlreadyExists)
	case errors.Is(err, document.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, document.ErrNotFound)
	case errors.Is(err, document.ErrConflict):
		return connect.NewError(connect.CodeAborted, document.ErrConflict)
	case errors.Is(err, document.ErrUnknownCommit):
		response := connect.NewError(connect.CodeUnavailable, document.ErrUnknownCommit)
		if detail, err := connect.NewErrorDetail(&flashlightv1.CommitOutcomeUnknown{}); err == nil {
			response.AddDetail(detail)
		}
		return response
	case errors.Is(err, document.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, document.ErrUnavailable)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	default:
		return connect.NewError(connect.CodeInternal, errors.New("internal database error"))
	}
}
