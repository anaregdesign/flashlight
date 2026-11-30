package adminapi

import (
	"context"
	"encoding/base64"
	"strings"

	"connectrpc.com/connect"
	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

func (h *handler) StartIndexCreation(ctx context.Context, req *connect.Request[adminv1.StartIndexCreationRequest]) (*connect.Response[adminv1.StartIndexCreationResponse], error) {
	operation, err := h.startIndex(ctx, admin.KindCreateIndex, req.Msg.GetRequestId(), fromIndex(req.Msg.GetIndex()))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartIndexCreationResponse{Operation: operation}), nil
}

func (h *handler) StartIndexRebuild(ctx context.Context, req *connect.Request[adminv1.StartIndexRebuildRequest]) (*connect.Response[adminv1.StartIndexRebuildResponse], error) {
	index := document.IndexDefinition{Collection: req.Msg.GetCollection(), Name: req.Msg.GetName()}
	operation, err := h.startIndex(ctx, admin.KindRebuildIndex, req.Msg.GetRequestId(), index)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartIndexRebuildResponse{Operation: operation}), nil
}

func (h *handler) StartIndexDrop(ctx context.Context, req *connect.Request[adminv1.StartIndexDropRequest]) (*connect.Response[adminv1.StartIndexDropResponse], error) {
	index := document.IndexDefinition{Collection: req.Msg.GetCollection(), Name: req.Msg.GetName()}
	operation, err := h.startIndex(ctx, admin.KindDropIndex, req.Msg.GetRequestId(), index)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartIndexDropResponse{Operation: operation}), nil
}

func (h *handler) startIndex(ctx context.Context, kind admin.Kind, requestID string, index document.IndexDefinition) (*adminv1.Operation, error) {
	actor, err := h.operator(ctx)
	if err != nil {
		return nil, err
	}
	operation, err := h.manager.StartIndex(ctx, kind, requestID, index, actor)
	if err != nil {
		return nil, rpcError(err)
	}
	return toOperation(operation), nil
}

func (h *handler) ListIndexes(_ context.Context, req *connect.Request[adminv1.ListIndexesRequest]) (*connect.Response[adminv1.ListIndexesResponse], error) {
	collection := req.Msg.GetCollection()
	if collection != "" && !(document.Key{Collection: collection, ID: "index"}).Valid() {
		return nil, rpcError(admin.ErrInvalidArgument)
	}
	limit := int(req.Msg.GetPageSize())
	switch {
	case req.Msg.GetPageSize() > maxPageSize:
		return nil, rpcError(admin.ErrInvalidArgument)
	case limit == 0:
		limit = 50
	}
	afterCollection, afterName, err := indexPosition(collection, req.Msg.GetPageToken())
	if err != nil {
		return nil, rpcError(err)
	}
	indexes := h.storage.AdminListIndexes(collection, afterCollection, afterName, limit+1)
	response := &adminv1.ListIndexesResponse{
		Indexes: make([]*adminv1.IndexDefinition, min(limit, len(indexes))),
	}
	if len(indexes) > limit {
		last := indexes[limit-1]
		response.NextPageToken = base64.RawURLEncoding.EncodeToString([]byte(collection + ":" + last.Collection + ":" + last.Name))
		indexes = indexes[:limit]
	}
	for i, index := range indexes {
		response.Indexes[i] = toIndex(index)
	}
	return connect.NewResponse(response), nil
}

func indexPosition(collection, token string) (string, string, error) {
	if token == "" {
		return collection, "", nil
	}
	encoding := base64.RawURLEncoding.Strict()
	if len(token) > encoding.EncodedLen(2*document.MaxCollectionBytes+document.MaxIndexNameBytes+2) {
		return "", "", admin.ErrInvalidArgument
	}
	raw, err := encoding.DecodeString(token)
	if err != nil {
		return "", "", admin.ErrInvalidArgument
	}
	filter, position, _ := strings.Cut(string(raw), ":")
	afterCollection, afterName, ok := strings.Cut(position, ":")
	if !ok || filter != collection || (collection != "" && afterCollection != collection) ||
		document.ValidateIndexName(afterCollection, afterName) != nil {
		return "", "", admin.ErrInvalidArgument
	}
	return afterCollection, afterName, nil
}

var indexFieldTypes = map[adminv1.IndexFieldType]document.FieldType{
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_STRING:    document.StringField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_INT64:     document.Int64Field,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_UINT64:    document.Uint64Field,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_DOUBLE:    document.DoubleField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_DECIMAL:   document.DecimalField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_BOOL:      document.BoolField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_DATE:      document.DateField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_TIMESTAMP: document.TimestampField,
	adminv1.IndexFieldType_INDEX_FIELD_TYPE_NULL:      document.NullField,
}

func toIndex(index document.IndexDefinition) *adminv1.IndexDefinition {
	fields := make([]*adminv1.IndexField, len(index.Fields))
	for i, field := range index.Fields {
		fields[i] = &adminv1.IndexField{Path: &flashlightv1.FieldPath{Segments: field.Path}}
		for protoType, fieldType := range indexFieldTypes {
			if fieldType == field.Type {
				fields[i].Type = protoType
				break
			}
		}
	}
	return &adminv1.IndexDefinition{Collection: index.Collection, Name: index.Name, Fields: fields}
}

func fromIndex(index *adminv1.IndexDefinition) document.IndexDefinition {
	fields := index.GetFields()
	if len(fields) > document.MaxIndexFields {
		return document.IndexDefinition{}
	}
	result := document.IndexDefinition{Collection: index.GetCollection(), Name: index.GetName()}
	result.Fields = make([]document.IndexField, len(fields))
	for i, field := range fields {
		result.Fields[i] = document.IndexField{Path: field.GetPath().GetSegments(), Type: indexFieldTypes[field.GetType()]}
	}
	return result
}
