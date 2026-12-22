package connectapi

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Registry is immutable while serving requests.
type Registry map[string]*document.Service

func (r Registry) resolve(name string) (*document.Service, error) {
	if _, err := sdk.NamespaceKeyspace(name); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid namespace"))
	}
	svc, ok := r[name]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("namespace not registered"))
	}
	return svc, nil
}

type handler struct {
	services Registry
}

func NewHandler(services Registry, interceptors ...connect.Interceptor) (string, http.Handler) {
	return pbconnect.NewDocumentServiceHandler(&handler{services: services},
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

func (h *handler) Get(ctx context.Context, req *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
	mask, err := readMask(req.Msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	doc, err := service.Get(ctx, fromKey(req.Msg.GetKey()))
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.GetResponse{Document: readDocument(doc, mask)}), nil
}

func (h *handler) List(ctx context.Context, req *connect.Request[pb.ListRequest]) (*connect.Response[pb.ListResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
	msg := req.Msg
	mask, err := readMask(msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	budget := responsePageBudget(mask, usesProtoJSON(req.Header()))
	page, err := service.List(ctx, msg.GetCollection(), msg.GetPageToken(), msg.GetPageSize(), budget)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &pb.ListResponse{
		Documents:     page.Documents,
		NextPageToken: page.NextToken,
	}
	return connect.NewResponse(response), nil
}

func (h *handler) Apply(ctx context.Context, req *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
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

	updateTime, err := service.Apply(ctx, operations)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &pb.ApplyResponse{}
	if updateTime != nil {
		response.UpdateTime = updateTime.Proto()
	}
	return connect.NewResponse(response), nil
}

func fromKey(key *pb.DocumentKey) document.Key {
	return document.Key{Collection: key.GetCollection(), ID: key.GetId()}
}

func fromOperation(operation *pb.Operation) (document.Operation, error) {
	if operation == nil {
		return document.Operation{}, document.ErrInvalidArgument
	}
	op := document.Operation{Key: fromKey(operation.GetKey())}
	current := operation.GetCurrentDocument()
	switch change := operation.GetChange().(type) {
	case *pb.Operation_Put:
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
		if raw := change.Put.GetExpireTime(); raw != nil {
			deadline, err := document.ParseUpdateTime(raw)
			if err != nil || mask != nil {
				return document.Operation{}, document.ErrInvalidArgument
			}
			op.ExpireTime = &deadline
		}
	case *pb.Operation_Delete:
		if change.Delete == nil {
			return document.Operation{}, document.ErrInvalidArgument
		}
		op.Kind = document.Delete
	case *pb.Operation_Check:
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

func fromPrecondition(current *pb.Precondition) (*document.Precondition, error) {
	if current == nil {
		return nil, nil
	}
	switch condition := current.GetConditionType().(type) {
	case *pb.Precondition_Exists:
		return &document.Precondition{Kind: document.ExistsCondition, Exists: condition.Exists}, nil
	case *pb.Precondition_UpdateTime:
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
	case errors.Is(err, document.ErrOffsetExpired):
		return connect.NewError(connect.CodeOutOfRange, document.ErrOffsetExpired)
	case errors.Is(err, document.ErrIndexNotReady), errors.Is(err, document.ErrChangeFeedNotReady):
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
		if detail, err := connect.NewErrorDetail(&pb.CommitOutcomeUnknown{}); err == nil {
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
		return connect.NewError(connect.CodeInternal, errors.New("internal namespace error"))
	}
}
