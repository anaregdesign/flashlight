package connectapi

import (
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

func readMask(mask *pb.DocumentMask) (*document.FieldMask, error) {
	if mask == nil {
		return nil, nil
	}
	if hasUnknownFields(mask.ProtoReflect()) {
		return nil, document.ErrInvalidArgument
	}
	fieldPaths := mask.GetFieldPaths()
	if len(fieldPaths) > document.MaxMaskPaths {
		return nil, document.ErrResourceLimit
	}
	paths := make([][]string, len(fieldPaths))
	for i, path := range fieldPaths {
		paths[i] = path.GetSegments()
	}
	parsed, err := document.ParseFieldMask(paths)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func readDocument(doc *document.Document, mask *document.FieldMask) *pb.Document {
	if mask == nil {
		return doc
	}
	return mask.Project(doc)
}

func toKey(key document.Key) *pb.DocumentKey {
	return &pb.DocumentKey{Collection: key.Collection, Id: key.ID}
}
