package provider

import "github.com/anaregdesign/flashlight/server/internal/document"

// NewService constructs a document service using the supplied store.
func NewService(store document.Store) *document.Service {
	return document.NewService(store)
}
