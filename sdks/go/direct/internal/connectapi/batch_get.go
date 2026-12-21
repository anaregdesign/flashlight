package connectapi

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func (h *handler) BatchGet(ctx context.Context, req *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error) {
	service, resolveErr := h.services.resolve(req.Msg.GetNamespace())
	if resolveErr != nil {
		return nil, resolveErr
	}
	msg := req.Msg
	input := msg.GetKeys()
	if len(input) > document.MaxBatchGetKeys {
		return nil, rpcError(document.ErrResourceLimit)
	}
	mask, err := readMask(msg.GetMask())
	if err != nil {
		return nil, rpcError(err)
	}
	var sources [document.MaxBatchGetKeys]int
	keys, err := uniqueBatchGetKeys(input, sources[:len(input)])
	if err != nil {
		return nil, rpcError(err)
	}
	found, err := service.BatchGet(ctx, keys)
	if err != nil {
		return nil, rpcError(err)
	}
	result := &pb.BatchGetResponse{Results: make([]*pb.BatchGetResult, 0, len(input))}
	json := usesProtoJSON(req.Header())
	total := 0
	if json {
		total = len(`{"results":[]}`)
	}
	appendResult := func(item *pb.BatchGetResult, size int) bool {
		total += size
		if json && len(result.Results) > 0 {
			total++
		}
		if total > MaxMessageBytes {
			return false
		}
		result.Results = append(result.Results, item)
		return true
	}
	var sizes [document.MaxBatchGetKeys]int
	for entry, err := range found {
		if err != nil {
			return nil, rpcError(err)
		}
		item := &pb.BatchGetResult{}
		if entry.Found {
			item.Result = &pb.BatchGetResult_Found{Found: readDocument(entry.Document, mask)}
		} else {
			item.Result = &pb.BatchGetResult_Missing{Missing: toKey(entry.Key)}
		}
		var size int
		if json {
			encoded, err := protojson.Marshal(item)
			if err != nil {
				return nil, rpcError(err)
			}
			size = len(encoded)
		} else {
			size = protowire.SizeTag(1) + protowire.SizeBytes(proto.Size(item))
		}
		sizes[len(result.Results)] = size
		if !appendResult(item, size) {
			return nil, rpcError(document.ErrResourceLimit)
		}
		// Consume repeated slots in order before asking storage for the next
		// distinct key. Every occurrence still uses the response byte budget.
		for slot := len(result.Results); slot < len(input) && sources[slot] != slot; slot++ {
			if err := ctx.Err(); err != nil {
				return nil, rpcError(err)
			}
			first := sources[slot]
			if !appendResult(result.Results[first], sizes[first]) {
				return nil, rpcError(document.ErrResourceLimit)
			}
		}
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

// uniqueBatchGetKeys returns keys in order of first appearance and records
// the original result slot to reuse for each occurrence.
func uniqueBatchGetKeys(input []*pb.DocumentKey, sources []int) ([]document.Key, error) {
	keys := make([]document.Key, 0, len(input))
	first := make(map[document.Key]int, len(input))
	for slot, raw := range input {
		key := fromKey(raw)
		if !key.Valid() {
			return nil, fmt.Errorf("key %d is invalid: %w", slot, document.ErrInvalidArgument)
		}
		if previous, ok := first[key]; ok {
			sources[slot] = previous
			continue
		}
		first[key] = slot
		sources[slot] = slot
		keys = append(keys, key)
	}
	return keys, nil
}
