package connectapi

import (
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

// MaxMessageBytes limits encoded message payloads, excluding HTTP and RPC framing.
const MaxMessageBytes = 4 << 20

// Reserve room for base64 expansion in ProtoJSON and document metadata and
// continuation tokens. Use the same page boundary for binary and JSON calls.
const maxPageBodyBytes = (MaxMessageBytes * 3 / 4) - (64 << 10)

func fitsPageBody(totalBodyBytes int) bool {
	return totalBodyBytes <= maxPageBodyBytes
}

func toDocuments(docs []document.Document) []*flashlightv1.Document {
	converted := make([]*flashlightv1.Document, len(docs))
	for i, doc := range docs {
		converted[i] = toDocument(doc)
	}
	return converted
}
