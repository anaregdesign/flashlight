package connectapi

import (
	"context"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

func (h *handler) Query(ctx context.Context, request *connect.Request[flashlightv1.QueryRequest]) (*connect.Response[flashlightv1.QueryResponse], error) {
	msg := request.Msg
	if len(msg.GetEqualPrefix()) > document.MaxIndexFields {
		return nil, rpcError(document.ErrInvalidArgument)
	}
	query := document.Query{
		Collection:  msg.GetCollection(),
		Index:       msg.GetIndex(),
		EqualPrefix: make([]document.Scalar, len(msg.GetEqualPrefix())),
		PageSize:    msg.GetPageSize(),
		PageToken:   msg.GetPageToken(),
	}
	for i, value := range msg.GetEqualPrefix() {
		scalar, err := fromScalar(value)
		if err != nil {
			return nil, rpcError(err)
		}
		query.EqualPrefix[i] = scalar
	}
	if interval := msg.GetNextRange(); interval != nil {
		var err error
		query.NextRange, err = fromRange(interval)
		if err != nil {
			return nil, rpcError(err)
		}
	}
	page, err := h.service.Query(ctx, query)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &flashlightv1.QueryResponse{
		Documents:     make([]*flashlightv1.Document, len(page.Documents)),
		NextPageToken: page.NextToken,
	}
	for i, doc := range page.Documents {
		response.Documents[i] = toDocument(doc)
	}
	return connect.NewResponse(response), nil
}

func fromRange(interval *flashlightv1.Range) (*document.QueryRange, error) {
	result := &document.QueryRange{}
	if lower := interval.GetLower(); lower != nil {
		scalar, err := fromScalar(lower)
		if err != nil {
			return nil, err
		}
		result.Lower = &scalar
	}
	if upper := interval.GetUpper(); upper != nil {
		scalar, err := fromScalar(upper)
		if err != nil {
			return nil, err
		}
		result.Upper = &scalar
	}
	return result, nil
}

func fromScalar(value *flashlightv1.Scalar) (document.Scalar, error) {
	switch v := value.GetValue().(type) {
	case *flashlightv1.Scalar_StringValue:
		return document.Scalar{Type: document.StringField, String: v.StringValue}, nil
	case *flashlightv1.Scalar_Int64Value:
		return document.Scalar{Type: document.Int64Field, Int64: v.Int64Value}, nil
	default:
		return document.Scalar{}, document.ErrInvalidArgument
	}
}
