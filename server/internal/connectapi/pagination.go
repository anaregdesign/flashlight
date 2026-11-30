package connectapi

import (
	"net/http"
	"strings"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// MaxMessageBytes limits encoded message payloads, excluding HTTP and RPC framing.
const MaxMessageBytes = 4 << 20

// Reserve space for the page envelope and the longest continuation token.
const pageDocumentsBytes = MaxMessageBytes - (64 << 10)

func usesProtoJSON(header http.Header) bool {
	return strings.Contains(header.Get("Content-Type"), "json")
}

func responsePageBudget(mask *document.FieldMask, json bool) *document.PageBudget {
	return &document.PageBudget{
		Limit: pageDocumentsBytes,
		Prepare: func(doc *document.Document) (*document.Document, int, error) {
			projected := readDocument(doc, mask)
			if !json {
				return projected, protowire.SizeTag(1) + protowire.SizeBytes(proto.Size(projected)), nil
			}
			encoded, err := protojson.Marshal(projected)
			return projected, len(encoded) + 1, err // Include a result array separator.
		},
	}
}
