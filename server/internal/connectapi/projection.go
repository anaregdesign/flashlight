package connectapi

import (
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

func readMask(mask *flashlightv1.DocumentMask, emptyMeansAll bool) (*document.FieldMask, error) {
	if mask == nil || emptyMeansAll && len(mask.GetFieldPaths()) == 0 {
		return nil, nil
	}
	parsed, err := document.ParseFieldMask(mask.GetFieldPaths())
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func readDocument(doc *document.Document, mask *document.FieldMask) *flashlightv1.Document {
	if mask == nil {
		return doc
	}
	return mask.Project(doc)
}

func toKey(key document.Key) *flashlightv1.DocumentKey {
	return &flashlightv1.DocumentKey{Collection: key.Collection, Id: key.ID}
}
