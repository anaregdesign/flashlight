package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// Only enabled policies require the TTL format. A reader unaware of TTL
// must not be allowed to drop selection metadata on a masked update.
func policyVersion(collections []string) (int, error) {
	if len(collections) == 0 {
		return manifestVersion, nil
	}
	return ttlManifestVersion, document.ValidateTTL(collections)
}

func (s *Store) ttlEnabled(collection string) bool { return slices.Contains(s.ttl, collection) }

// Collector owns one volatile cursor in a single immutable manifest and
// collection. Use one goroutine per cursor. Opening a new Store starts over.
type Collector struct {
	store      *Store
	collection string
	after      []byte
	token      []byte
}

// TTLCollectors returns independent cursors for the explicitly enrolled
// collections. The caller schedules passes and owns their lifetimes.
func (s *Store) TTLCollectors() []*Collector {
	var collectors []*Collector
	for _, collection := range s.ttl {
		collectors = append(collectors, &Collector{store: s, collection: collection})
	}
	return collectors
}

// Pass consumes at most budget physical keys from one bounded transport
// page. Count markers, skipped documents and conflicts too. Advance before
// attempting a guarded delete so errors cannot strand subsequent keys.
func (c *Collector) Pass(ctx context.Context, budget uint32) error {
	if budget == 0 || budget > 128 || c.store == nil || !c.store.ttlEnabled(c.collection) {
		return document.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	prefix := collectionPrefix(c.collection)
	lower := prefix
	if c.after != nil {
		lower = afterKey(c.after)
	}
	page, err := c.store.space.Scan(ctx, &hitch.ScanRequest{
		Range: &hitch.KeyRange{Start: lower, End: prefixEnd(prefix)}, Limit: budget, PageToken: c.token,
	})
	if err != nil {
		c.token = nil
		return storageError(err)
	}
	if page == nil || len(page.Records) > int(budget) {
		return errors.New("invalid Hitch TTL page")
	}
	if len(page.Records) == 0 && len(page.NextPageToken) != 0 {
		if bytes.Equal(page.NextPageToken, c.token) {
			c.token = nil
			return errors.New("Hitch TTL scan did not advance")
		}
		c.token = bytes.Clone(page.NextPageToken)
		return nil
	}
	c.token = nil
	for _, record := range page.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		encoded := record.GetKey()
		if !bytes.HasPrefix(encoded, prefix) || bytes.Compare(encoded, c.after) <= 0 {
			return errors.New("out of order Hitch TTL key")
		}
		c.after = bytes.Clone(encoded)
		key, err := decodePrimaryKey(encoded)
		if err != nil {
			return err
		}
		row, err := decodeRow(record, key, encoded)
		if err != nil {
			return err
		}
		deadline, ok := c.store.due(row)
		if !ok {
			continue
		}
		if err := c.store.reclaim(ctx, key, row.last, deadline); err != nil {
			if errors.Is(err, errPolicyChanged) {
				c.after = nil
			}
			return err
		}
	}
	if len(page.NextPageToken) == 0 {
		c.after = nil
	}
	return nil
}

var errPolicyChanged = errors.New("Document TTL manifest changed")

func (s *Store) due(row documentRow) (document.UpdateTime, bool) {
	deadline, err := document.ParseUpdateTime(row.live.GetExpireTime())
	if err != nil {
		return 0, false
	}
	now := s.now().UTC()
	return deadline, now.Year() >= 1 && now.Year() <= 9999 && int64(deadline) <= now.UnixMicro()
}

// reclaim uses the ordinary Delete planner. It additionally fences the
// immutable policy with the manifest revision in the very same transaction.
// A stale replica, interleaved write or another collector cannot bypass
// either revision guard. No retry here, even on a definite conflict.
func (s *Store) reclaim(ctx context.Context, key document.Key, version, deadline document.UpdateTime) error {
	operations := []document.Operation{{Kind: document.Delete, Key: key,
		Precondition: &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: version}}}
	if err := s.claims.acquire(ctx, operations); err != nil {
		return err
	}
	defer s.claims.release(operations)
	encoded := storageKey(key)
	results, err := s.space.BatchGetKeys(ctx, [][]byte{encoded, catalogKey})
	if err != nil {
		return storageError(err)
	}
	if len(results) != 2 {
		return errors.New("incomplete Hitch TTL preparation")
	}
	manifest := results[1].GetRecord()
	if !s.ttlEnabled(key.Collection) || len(manifest.GetRevision()) == 0 || !bytes.Equal(manifest.GetKey(), catalogKey) ||
		!bytes.Equal(manifest.GetValue(), s.catalog) {
		return errPolicyChanged
	}
	row, err := decodeRow(results[0].GetRecord(), key, encoded)
	if err != nil {
		return err
	}
	if row.last != version || row.live == nil {
		return nil
	}
	request, _, err := s.plan(ctx, operations, [][]byte{encoded}, results[:1])
	if err != nil {
		return err
	}
	request.Checks = append(request.Checks, checkedRecord(catalogKey, manifest))
	if err := validateBatch(request); err != nil {
		return err
	}
	if d, ok := s.due(row); !ok || d != deadline {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err = s.commit(ctx, request)
	if errors.Is(err, hitch.ErrUnknownCommit) {
		return storageError(err)
	}
	if err == nil || err == errCheckFailed || errors.Is(err, hitch.ErrTransactionConflict) {
		return nil
	}
	return storageError(err)
}
