package connectapi

import (
	"net/http"
	"strings"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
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

// pageBuilder retains results while applying projection and the output limit.
type pageBuilder struct {
	documents []*flashlightv1.Document
	mask      *document.FieldMask
	json      bool
}

func (b *pageBuilder) budget() *document.PageBudget {
	return &document.PageBudget{Limit: pageDocumentsBytes, Size: b.size}
}

func (b *pageBuilder) size(doc *document.Document) (int, error) {
	projected := readDocument(doc, b.mask)
	b.documents = append(b.documents, projected)
	if !b.json {
		return protowire.SizeTag(1) + protowire.SizeBytes(proto.Size(projected)), nil
	}
	encoded, err := protojson.Marshal(projected)
	if err != nil {
		return 0, err
	}
	return len(encoded) + 1, nil // Account for a separator in the result array.
}

func (b *pageBuilder) kept(page document.Page) []*flashlightv1.Document {
	// Page.Add may measure one last document that would exceed the byte budget.
	return b.documents[:len(page.Documents)]
}
