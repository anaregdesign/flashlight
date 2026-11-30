package connectapi

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

type handler struct {
	service *document.Service
}

func NewHandler(service *document.Service, interceptors ...connect.Interceptor) (string, http.Handler) {
	return flashlightv1connect.NewDocumentServiceHandler(
		&handler{service: service},
		connect.WithReadMaxBytes(MaxMessageBytes),
		connect.WithSendMaxBytes(MaxMessageBytes),
		connect.WithInterceptors(interceptors...),
	)
}

func (h *handler) Get(ctx context.Context, req *connect.Request[flashlightv1.GetRequest]) (*connect.Response[flashlightv1.GetResponse], error) {
	doc, err := h.service.Get(ctx, fromKey(req.Msg.GetKey()))
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&flashlightv1.GetResponse{Document: toDocument(doc)}), nil
}

func (h *handler) List(ctx context.Context, req *connect.Request[flashlightv1.ListRequest]) (*connect.Response[flashlightv1.ListResponse], error) {
	msg := req.Msg
	page, err := h.service.List(ctx, msg.GetCollection(), msg.GetPageToken(), msg.GetPageSize(), fitsPageBody)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ListResponse{
		Documents:     toDocuments(page.Documents),
		NextPageToken: page.NextToken,
	}
	return connect.NewResponse(response), nil
}

func (h *handler) Apply(ctx context.Context, req *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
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

	revisions, err := h.service.Apply(ctx, operations)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ApplyResponse{Revisions: make([][]byte, len(revisions))}
	for i := range revisions {
		response.Revisions[i] = revisions[i][:]
	}
	return connect.NewResponse(response), nil
}

func fromKey(key *flashlightv1.DocumentKey) document.Key {
	return document.Key{Collection: key.GetCollection(), ID: key.GetId()}
}

func toDocument(doc document.Document) *flashlightv1.Document {
	return &flashlightv1.Document{
		Key:      &flashlightv1.DocumentKey{Collection: doc.Key.Collection, Id: doc.Key.ID},
		JsonBody: doc.Body,
		Revision: doc.Revision[:],
	}
}

func fromOperation(operation *flashlightv1.Operation) (document.Operation, error) {
	op := document.Operation{Key: fromKey(operation.GetKey())}
	var expected []byte
	switch change := operation.GetChange().(type) {
	case *flashlightv1.Operation_Put:
		op.Body = change.Put.GetJsonBody()
		switch condition := change.Put.GetCondition().(type) {
		case *flashlightv1.Put_IfAbsent:
			op.Kind = document.PutIfAbsent
			return op, nil
		case *flashlightv1.Put_ExpectedRevision:
			op.Kind = document.PutIfRevisionMatches
			expected = condition.ExpectedRevision
		default:
			return document.Operation{}, document.ErrInvalidArgument
		}
	case *flashlightv1.Operation_Delete:
		op.Kind = document.Delete
		expected = change.Delete.GetExpectedRevision()
	case *flashlightv1.Operation_CheckRevision:
		op.Kind = document.CheckRevision
		expected = change.CheckRevision.GetExpectedRevision()
	default:
		return document.Operation{}, document.ErrInvalidArgument
	}
	var err error
	op.Expected, err = document.ParseRevision(expected)
	return op, err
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
