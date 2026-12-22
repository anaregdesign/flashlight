package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"math"
	"slices"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const rebuildPageSize = 8

type RebuildOptions struct {
	RunID, CheckpointFile string
	Resume                bool
	Progress              func(RebuildProgress)
}

// RebuildProgress counts complete, nonempty pages, including deletion markers.
// A resumed run reports cumulative progress. Document IDs stay in the checkpoint.
type RebuildProgress struct {
	Collection     string
	Pages, Records uint64
	Done           bool
}

// Rebuild visits every primary in each asynchronously indexed collection.
// A resumed sweep requires the same uninterrupted quiescent maintenance window.
// It never consumes changes or modifies a subscription cursor.
func (s *Store) Rebuild(ctx context.Context, opts RebuildOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cp, err := s.startRebuild(ctx, opts)
	if err != nil {
		return err
	}
	if opts.Resume && opts.Progress != nil {
		opts.Progress(cp.RebuildProgress)
	}
	if cp.Done {
		return nil
	}

	var collections []string
	for name := range s.indexes {
		if name >= cp.Collection && s.projects(name) {
			collections = append(collections, name)
		}
	}
	slices.Sort(collections)
	for _, name := range collections {
		prefix := collectionPrefix(name)
		lower := prefix
		if name == cp.Collection {
			lower = afterKey(storageKey(document.Key{Collection: name, ID: cp.LastID}))
		}
		scan := &hitch.ScanRequest{Range: &hitch.KeyRange{Start: lower, End: prefixEnd(prefix)}, Limit: rebuildPageSize}
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			page, err := s.space.Scan(ctx, scan)
			if err != nil {
				return projectionError(err)
			}
			if page == nil || len(page.Records) > rebuildPageSize ||
				len(page.NextPageToken) != 0 && bytes.Equal(scan.PageToken, page.NextPageToken) {
				return errors.New("invalid or stalled rebuild scan page")
			}
			next := page.NextPageToken
			keys := make([]document.Key, 0, len(page.Records))
			for _, row := range page.Records {
				key, err := decodePrimaryKey(row.GetKey())
				if err != nil || key.Collection != name || bytes.Compare(row.GetKey(), lower) < 0 {
					return errors.New("invalid or unordered rebuild scan key")
				}
				keys = append(keys, key)
				lower = afterKey(row.GetKey())
			}
			if len(keys) != 0 {
				if cp.Records > math.MaxUint64-uint64(len(keys)) {
					return errors.New("rebuild progress exhausted")
				}
				// Re-read under revision/absence guards. A subdivision can succeed
				// before another fails. Only the whole page advances the checkpoint.
				if err := s.reconcileBatch(ctx, keys); err != nil {
					return err
				}
				cp.Collection, cp.LastID = name, keys[len(keys)-1].ID
				cp.Pages++
				cp.Records += uint64(len(keys))
				if err := cp.publish(ctx, opts); err != nil {
					return err
				}
			}
			if len(next) == 0 {
				break
			}
			// Hitch tokens are only valid for this exact scan. A new invocation
			// uses the strict lower bound from the last confirmed document key.
			scan.PageToken = next
		}
	}
	inc, err := s.rebuildLayout(ctx)
	if err != nil {
		return err
	}
	if inc != cp.Scope.Incarnation {
		return document.ErrChangeFeedNotReady
	}
	cp.Done = true
	return cp.publish(ctx, opts)
}

func (cp *rebuildCheckpoint) publish(ctx context.Context, opts RebuildOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.CheckpointFile != "" {
		if err := cp.save(opts.CheckpointFile, false); err != nil {
			return err
		}
	}
	if opts.Progress != nil {
		opts.Progress(cp.RebuildProgress)
	}
	return nil
}
