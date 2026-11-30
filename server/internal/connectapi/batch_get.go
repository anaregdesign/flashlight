package connectapi

import (
	"context"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func (h *handler) batchGet(ctx context.Context, req *flashlightv1.BatchGetRequest) ([]document.LookupResult, *document.FieldMask, error) {
	if len(req.GetKeys()) > document.MaxBatchGetKeys {
		return nil, nil, document.ErrResourceLimit
	}
	mask, err := readMask(req.GetMask(), false)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]document.Key, len(req.GetKeys()))
	for i, key := range req.GetKeys() {
		keys[i] = fromKey(key)
	}
	found, err := h.service.BatchGet(ctx, keys)
	return found, mask, err
}

func (h *handler) BatchGet(ctx context.Context, req *connect.Request[flashlightv1.BatchGetRequest]) (*connect.Response[flashlightv1.BatchGetResponse], error) {
	found, mask, err := h.batchGet(ctx, req.Msg)
	if err != nil {
		return nil, rpcError(err)
	}
	result := &flashlightv1.BatchGetResponse{Results: make([]*flashlightv1.BatchGetResult, len(found))}
	json := usesProtoJSON(req.Header())
	total := 0
	if json {
		total = len(`{"results":[]}`)
	}
	for i, entry := range found {
		item := &flashlightv1.BatchGetResult{}
		if entry.Found {
			item.Result = &flashlightv1.BatchGetResult_Found{Found: readDocument(entry.Document, mask)}
		} else {
			item.Result = &flashlightv1.BatchGetResult_Missing{Missing: toKey(entry.Key)}
		}
		if json {
			encoded, err := protojson.Marshal(item)
			if err != nil {
				return nil, rpcError(err)
			}
			total += len(encoded) + 1
		} else {
			total += protowire.SizeTag(1) + protowire.SizeBytes(proto.Size(item))
		}
		if total > MaxMessageBytes {
			return nil, rpcError(document.ErrResourceLimit)
		}
		result.Results[i] = item
	}
	return connect.NewResponse(result), nil
}
