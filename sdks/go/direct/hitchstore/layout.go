package hitchstore

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func layout(ctx context.Context, space *hitch.Keyspace, feed *document.ChangeFeed) ([]byte, error) {
	m, err := space.TopicMetadata(ctx, feed.Topic)
	if err != nil {
		return nil, storageError(err)
	}
	if m == nil || m.Keyspace != space.Name() || m.TopicID != feed.Topic || !document.MatchesLayout(feed.Partitions, feed.Revision(), m.Partitions, m.Revision, len(m.Incarnation) > 0) {
		return nil, document.ErrChangeFeedNotReady
	}
	return m.Incarnation, nil
}

// Check the entire projection before using a checkpoint, then again before
// publishing completion. A normal reader never asks for this Group.
func (s *Store) rebuildLayout(ctx context.Context) (string, error) {
	topic, n := s.ProjectionFeed()
	if topic == "" || s.messages == nil {
		return "", document.ErrChangeFeedNotReady
	}
	var pin string
	if space, ok := s.space.(*hitch.Keyspace); ok {
		raw, err := layout(ctx, space, s.feed)
		if err != nil {
			return "", err
		}
		pin = string(raw)
	}
	for i := range n {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		state, err := s.messages.Inspect(ctx, hitch.Subscription{TopicID: topic, Partition: i, Group: document.ProjectionGroup, RoutingRevision: s.feed.Revision(), ClusterIncarnation: []byte(pin)})
		if err != nil {
			return "", projectionDeliveryError(err)
		}
		if !state.GetExists() || len(state.Incarnation) == 0 || len(state.Incarnation) > 64 || !document.MatchesLayout(n, s.feed.Revision(), state.Partitions, state.RoutingRevision, pin == "" || pin == string(state.Incarnation)) {
			return "", document.ErrChangeFeedNotReady
		}
		if err := validateProjection(state); err != nil {
			return "", err
		}
		pin = string(state.Incarnation)
		s.telemetry.InspectAt(i, state, time.Now())
	}
	return hex.EncodeToString([]byte(pin)), nil
}
