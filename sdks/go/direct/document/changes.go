package document

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// ChangeFeed is immutable for a Keyspace. Only the listed collections publish.
type ChangeFeed struct {
	RoutingRevision uint64   `json:"routing_revision,omitempty"`
	Topic           string   `json:"topic"`
	Partitions      uint32   `json:"partitions"`
	Collections     []string `json:"collections"`
}

// Each partition needs one uint64 in the 1 MiB Hitch revision vector.
const MaxProjectionPartitions = (1 << 20) / 8

// Revision selects the initial routing layout unless explicitly pinned.
func (f *ChangeFeed) Revision() uint64 { return max(1, f.RoutingRevision) }

// MatchesLayout also rejects incomplete observations and a changed cluster.
func MatchesLayout(count uint32, revision uint64, observed uint32, current uint64, same bool) bool {
	return same && count > 0 && count <= MaxProjectionPartitions && observed == count && revision != 0 && revision == current
}

const ProjectionGroup = "flashlight-projections"

var ErrOffsetExpired = errors.New("change offset expired")
var ErrChangeFeedNotReady = errors.New("change feed is not ready")

var messagingName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}$")

func ValidMessagingName(name string) bool { return messagingName.MatchString(name) }

func (f *ChangeFeed) Includes(collection string) bool {
	return f != nil && slices.Contains(f.Collections, collection)
}

func (f *ChangeFeed) Validate(defs []IndexDefinition) error {
	if f != nil {
		if !ValidMessagingName(f.Topic) || f.Partitions == 0 || f.Partitions > MaxProjectionPartitions || len(f.Collections) == 0 || len(f.Collections) > 256 {
			return fmt.Errorf("invalid change topic, partition count or collection list: %w", ErrInvalidArgument)
		}
		for i, col := range f.Collections {
			if !validName(col, MaxCollectionBytes) || slices.Contains(f.Collections[:i], col) {
				return fmt.Errorf("invalid or repeated change collection: %w", ErrInvalidArgument)
			}
		}
	}
	for _, d := range defs {
		if d.Async && !f.Includes(d.Collection) {
			return fmt.Errorf("asynchronous index %q requires an enrolled collection: %w", d.Name, ErrInvalidArgument)
		}
	}
	return nil
}

type Subscription struct {
	Group, Consumer    string
	Partition          uint32
	Generation         uint64
	ClusterIncarnation string
}

type Change struct {
	EventID []byte
	Offset  uint64
	Key     Key
	Updated UpdateTime
	Deleted bool
}

type Delivery struct {
	Changes           []Change
	Token             []byte
	Next, Oldest, End uint64
	Expired           bool
}

// WatchChanges calls send synchronously. AckChanges confirms matching events. Hitch skips nonmatches.
func (s *Service) WatchChanges(ctx context.Context, sub Subscription, origin bool, send func(Delivery) error) error {
	return s.store.WatchChanges(ctx, sub, origin, send)
}

func (s *Service) AckChanges(ctx context.Context, sub Subscription, token []byte) (uint64, error) {
	return s.store.AckChanges(ctx, sub, token)
}

func (s *Service) Count(ctx context.Context, q Query) (uint64, error) {
	if err := ValidateIndexName(q.Collection, q.Index); err != nil {
		return 0, err
	}
	return s.store.Count(ctx, q)
}
