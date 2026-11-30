package connectapi

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type handler struct {
	service *document.Service
}

func NewHandler(service *document.Service, interceptors ...connect.Interceptor) (string, http.Handler) {
	return flashlightv1connect.NewDocumentServiceHandler(&handler{service: service},
		connect.WithReadMaxBytes(MaxMessageBytes),
		connect.WithSendMaxBytes(MaxMessageBytes),
		// Replace the bundled codec so the server advertises gzip once.
		connect.WithCompression("gzip", nil, nil),
		connect.WithCompression("gzip", func() connect.Decompressor { return &gzip.Reader{} }, newDocumentGzipWriter),
		connect.WithInterceptors(interceptors...),
		connect.WithCodec(strictJSONCodec{name: "json"}),
		connect.WithCodec(strictJSONCodec{name: "json; charset=utf-8"}),
	)
}

func newDocumentGzipWriter() connect.Compressor {
	// Level 3 reduces encoding work while keeping page sizes close to the default level.
	writer, err := gzip.NewWriterLevel(io.Discard, 3)
	if err != nil {
		panic(err)
	}
	return writer
}

func (h *handler) Get(ctx context.Context, req *connect.Request[flashlightv1.GetRequest]) (*connect.Response[flashlightv1.GetResponse], error) {
	mask, err := readMask(req.Msg.GetMask())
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
	mask, err := readMask(msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	budget := responsePageBudget(mask, usesProtoJSON(req.Header()))
	page, err := h.service.List(ctx, msg.GetCollection(), msg.GetPageToken(), msg.GetPageSize(), budget)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ListResponse{
		Documents:     page.Documents,
		NextPageToken: page.NextToken,
	}
	return connect.NewResponse(response), nil
}

func (h *handler) Apply(ctx context.Context, req *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
	if hasUnknownFields(req.Msg.ProtoReflect()) {
		return nil, rpcError(document.ErrInvalidArgument)
	}
	changes := req.Msg.GetBatch()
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

	updateTime, err := h.service.Apply(ctx, operations)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.ApplyResponse{}
	if updateTime != nil {
		response.UpdateTime = updateTime.Proto()
	}
	return connect.NewResponse(response), nil
}

func fromKey(key *flashlightv1.DocumentKey) document.Key {
	return document.Key{Collection: key.GetCollection(), ID: key.GetId()}
}

func fromOperation(operation *flashlightv1.Operation) (document.Operation, error) {
	if operation == nil {
		return document.Operation{}, document.ErrInvalidArgument
	}
	op := document.Operation{Key: fromKey(operation.GetKey())}
	current := operation.GetCurrentDocument()
	switch change := operation.GetChange().(type) {
	case *flashlightv1.Operation_Put:
		if change.Put == nil {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Put
		op.Body = change.Put.GetBody()
		mask, err := readMask(change.Put.GetUpdateMask())
		if err != nil {
			return document.Operation{}, err
		}
		op.UpdateMask = mask
	case *flashlightv1.Operation_Delete:
		if change.Delete == nil {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Delete
	case *flashlightv1.Operation_Check:
		if change.Check == nil {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Check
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

// hasUnknownFields rejects fields with no meaning to the current write contract.
func hasUnknownFields(message protoreflect.Message) bool {
	if len(message.GetUnknown()) != 0 {
		return true
	}
	var found bool
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.Message() == nil {
			return true
		}
		switch {
		case field.IsMap():
			if field.MapValue().Message() != nil {
				value.Map().Range(func(_ protoreflect.MapKey, item protoreflect.Value) bool {
					found = hasUnknownFields(item.Message())
					return !found
				})
			}
		case field.IsList():
			list := value.List()
			for i := 0; i < list.Len() && !found; i++ {
				found = hasUnknownFields(list.Get(i).Message())
			}
		default:
			found = hasUnknownFields(value.Message())
		}
		return !found
	})
	return found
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
