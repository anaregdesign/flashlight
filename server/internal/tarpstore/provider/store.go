package provider

import (
	"context"

	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

// OpenStore opens the document store for the serving process.
func OpenStore(ctx context.Context, dir string, observer tarpstore.ApplyObserver) (*tarpstore.Store, error) {
	return tarpstore.OpenWithObserver(ctx, dir, observer)
}
