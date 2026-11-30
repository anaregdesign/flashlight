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

func (h *handler) BatchGet(ctx context.Context, req *connect.Request[flashlightv1.BatchGetRequest]) (*connect.Response[flashlightv1.BatchGetResponse], error) {
	msg := req.Msg
	if len(msg.GetKeys()) > document.MaxBatchGetKeys {
		return nil, rpcError(document.ErrResourceLimit)
	}
	mask, err := readMask(msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	keys := make([]document.Key, len(msg.GetKeys()))
	for i, key := range msg.GetKeys() {
		keys[i] = fromKey(key)
	}
	found, err := h.service.BatchGet(ctx, keys)
	if err != nil {
		return nil, rpcError(err)
	}
	result := &flashlightv1.BatchGetResponse{Results: make([]*flashlightv1.BatchGetResult, 0, len(keys))}
	json := usesProtoJSON(req.Header())
	total := 0
	if json {
		total = len(`{"results":[]}`)
	}
	for entry, err := range found {
		if err != nil {
			return nil, rpcError(err)
		}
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
			total += len(encoded)
			if len(result.Results) > 0 {
				total++
			}
		} else {
			total += protowire.SizeTag(1) + protowire.SizeBytes(proto.Size(item))
		}
		if total > MaxMessageBytes {
			return nil, rpcError(document.ErrResourceLimit)
		}
		result.Results = append(result.Results, item)
	}
	// ProtoJSON may add spaces to the response's separators. Close to the
	// limit, measure the actual list envelope to account for that formatting.
	if json && total+len(result.Results) > MaxMessageBytes {
		encoded, err := protojson.Marshal(result)
		if err != nil {
			return nil, rpcError(err)
		}
		if len(encoded) > MaxMessageBytes {
			return nil, rpcError(document.ErrResourceLimit)
		}
	}
	return connect.NewResponse(result), nil
}
