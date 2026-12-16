package connectapi

import (
	"context"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

func (h *handler) Query(ctx context.Context, request *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	service, resolveErr := h.services.resolve(request.Msg.GetDatabase())
	if resolveErr != nil {
		return nil, resolveErr
	}
	query, err := fromQuery(request.Msg)
	if err != nil {
		return nil, rpcError(err)
	}
	mask, err := readMask(request.Msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	budget := responsePageBudget(mask, usesProtoJSON(request.Header()))
	page, err := service.Query(ctx, query, budget)
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&pb.QueryResponse{
		Documents:     page.Documents,
		NextPageToken: page.NextToken,
	}), nil
}

func fromQuery(msg *pb.QueryRequest) (document.Query, error) {
	if len(msg.GetEqualPrefix()) > document.MaxIndexFields {
		return document.Query{}, document.ErrInvalidArgument
	}
	query := document.Query{
		Collection:    msg.GetCollection(),
		Index:         msg.GetIndex(),
		EqualPrefix:   make([]document.Scalar, len(msg.GetEqualPrefix())),
		AllowEventual: msg.GetAllowEventual(),
		PageSize:      msg.GetPageSize(),
		PageToken:     msg.GetPageToken(),
	}
	for i, value := range msg.GetEqualPrefix() {
		scalar, err := fromScalar(value)
		if err != nil {
			return document.Query{}, err
		}
		query.EqualPrefix[i] = scalar
	}
	if interval := msg.GetNextRange(); interval != nil {
		var err error
		query.NextRange, err = fromRange(interval)
		if err != nil {
			return document.Query{}, err
		}
	}
	return query, nil
}

func fromRange(interval *pb.Range) (*document.QueryRange, error) {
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

func fromScalar(value *pb.Scalar) (document.Scalar, error) {
	switch v := value.GetValue().(type) {
	case *pb.Scalar_StringValue:
		return document.Scalar{Type: document.StringField, String: v.StringValue}, nil
	case *pb.Scalar_IntegerValue:
		return document.Scalar{Type: document.Int64Field, Int64: v.IntegerValue}, nil
	case *pb.Scalar_UnsignedIntegerValue:
		return document.Scalar{Type: document.Uint64Field, Uint64: v.UnsignedIntegerValue}, nil
	case *pb.Scalar_DoubleValue:
		return document.Scalar{Type: document.DoubleField, Double: v.DoubleValue}, nil
	case *pb.Scalar_BooleanValue:
		return document.Scalar{Type: document.BoolField, Bool: v.BooleanValue}, nil
	case *pb.Scalar_DecimalValue:
		return document.Scalar{Type: document.DecimalField, Decimal: v.DecimalValue}, nil
	case *pb.Scalar_DateValue:
		date := v.DateValue
		return document.Scalar{Type: document.DateField, Date: document.Date{Year: date.GetYear(), Month: date.GetMonth(), Day: date.GetDay()}}, nil
	case *pb.Scalar_TimestampValue:
		timestamp := v.TimestampValue
		if timestamp == nil {
			return document.Scalar{}, document.ErrInvalidArgument
		}
		return document.Scalar{Type: document.TimestampField, Timestamp: document.Timestamp{Seconds: timestamp.GetSeconds(), Nanos: timestamp.GetNanos()}}, nil
	case *pb.Scalar_NullValue:
		if v.NullValue == pb.NullValue_NULL_VALUE_NULL {
			return document.Scalar{Type: document.NullField}, nil
		}
	}
	return document.Scalar{}, document.ErrInvalidArgument
}
