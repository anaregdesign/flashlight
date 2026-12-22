// Package management assigns projection partitions and provisions external
// readers. Durable ownership and progress live exclusively in Hitch.
package management

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	sdk "github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

type ExternalGroup struct {
	Group      string `json:"group"`
	Principal  string `json:"principal"`
	Collection string `json:"collection"`
	Retention  string `json:"retention"`
	Start      string `json:"start"`
}

// Config describes an explicit subscription and projection assignment policy.
type Config struct {
	Namespace string
	Feed      *document.ChangeFeed
	Principal string
	Workers   []string
	Selector  string
	Groups    []ExternalGroup
}

var principalID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")

func ValidPrincipal(name string) bool { return principalID.MatchString(name) }

// Validate rejects malformed assignments before any subscription is created.
func (m Config) Validate() error {
	if _, err := sdk.NamespaceKeyspace(m.Namespace); err != nil || m.Feed == nil {
		return errors.New("a registered namespace and change feed are required")
	}
	if err := m.Feed.Validate(nil); err != nil {
		return err
	}
	if m.Selector != "" && m.Workers != nil || (m.Selector != "" || m.Workers != nil) != (m.Principal != "") || m.Principal != "" && !ValidPrincipal(m.Principal) {
		return errors.New("supply a projection principal with exactly one selector or worker roster")
	}
	if m.Principal == "" && len(m.Groups) == 0 {
		return errors.New("no subscription or assignment requested")
	}
	if m.Workers != nil {
		if err := validateRoster(slices.Clone(m.Workers), m.Principal); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, g := range m.Groups {
		if !document.ValidMessagingName(g.Group) || g.Group == document.ProjectionGroup || seen[g.Group] ||
			!ValidPrincipal(g.Principal) || g.Collection != "" && !m.Feed.Includes(g.Collection) ||
			g.Retention != "protected" && g.Retention != "replay" || g.Start != "origin" && g.Start != "earliest" && g.Start != "latest" {
			return errors.New("invalid, duplicate or reserved subscription group")
		}
		seen[g.Group] = true
	}
	return nil
}

type admin interface {
	TopicMetadata(context.Context, string, string) (*hitch.TopicMetadata, error)
	Inspect(context.Context, *hitch.ClusterTopicPartition, string) (*hitch.ClusterInspectResponse, error)
	Control(context.Context, *hitch.ClusterControlRequest) (*hitch.ClusterControlResponse, error)
	Rebalance(context.Context, hitch.RebalancePlan) ([]*hitch.ClusterControlResponse, error)
}

type controller struct {
	admin       admin
	settings    Config
	metrics     *operations.Metrics
	incarnation []byte
}

func Manage(ctx context.Context, settings Config, a admin, m *operations.Metrics) error {
	settings.Workers = slices.Clone(settings.Workers)
	c := controller{admin: a, settings: settings, metrics: m}
	if err := settings.Validate(); err != nil {
		return err
	}
	for _, group := range settings.Groups {
		if err := c.create(ctx, group); err != nil {
			return err
		}
	}
	if settings.Selector == "" {
		if settings.Workers == nil {
			return nil
		}
		return c.assign(ctx, func(context.Context) ([]string, error) { return settings.Workers, nil })
	}
	list, err := podDiscovery(settings.Selector)
	if err != nil {
		return err
	}
	return c.reconcile(ctx, list)
}

func (c *controller) reconcile(ctx context.Context, list roster) error {
	for ctx.Err() == nil {
		if err := c.assign(ctx, list); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !temporary(err) {
				return err
			}
			c.metrics.Retry()
			slog.Warn("assignment reconciliation deferred", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(observationDelay()):
		}
	}
	return nil
}

func (c *controller) inspect(ctx context.Context, topic *hitch.ClusterTopicPartition, group string) (*hitch.ClusterInspectResponse, error) {
	s, err := c.admin.Inspect(ctx, topic, group)
	if err != nil {
		return nil, err
	}
	if len(s.GetIncarnation()) == 0 || s.RoutingRevision != c.settings.Feed.Revision() || s.Partitions != c.settings.Feed.Partitions || c.incarnation != nil && !bytes.Equal(s.Incarnation, c.incarnation) {
		return nil, errors.New("Hitch cluster incarnation or partition count mismatch")
	}
	c.incarnation = s.Incarnation
	return s, nil
}

// CREATE only. A rerun must never reset a position, demote a protected Group
// or recreate an operator tombstone, even after a partially successful run.
func (c *controller) create(ctx context.Context, g ExternalGroup) error {
	key, err := sdk.NamespaceKeyspace(c.settings.Namespace)
	if err != nil {
		return err
	}
	policy := &hitch.ClusterSubscriptionPolicy{Principals: []string{g.Principal}, Protected: g.Retention == "protected", Kind: hitch.ClusterEventKind_EVENT_KIND_PUBLICATION}
	if g.Collection != "" {
		policy.KeyPrefix = hitchstore.CollectionPrefix(g.Collection)
	}
	for i := range c.settings.Feed.Partitions {
		topic := &hitch.ClusterTopicPartition{Keyspace: key, TopicId: c.settings.Feed.Topic, Partition: i}
		s, err := c.inspect(ctx, topic, g.Group)
		if err != nil {
			return err
		}
		if s.Exists && proto.Equal(s.Policy, policy) && !s.OffsetExpired && s.Assignment == nil {
			continue
		}
		if s.Exists || s.Revision != 0 {
			return fmt.Errorf("group %s partition %d has conflicting policy, expired progress or a tombstone", g.Group, i)
		}
		req := &hitch.ClusterControlRequest{RoutingRevision: c.settings.Feed.Revision(), Topic: topic, Group: g.Group, ExpectedIncarnation: s.Incarnation, ExpectedRevision: s.Revision,
			Action: hitch.ClusterControlAction_CONTROL_ACTION_CREATE, Policy: policy, Reason: "Flashlight external reader at " + g.Start}
		switch g.Start {
		case "origin":
			req.Start = &hitch.ClusterControlRequest_Offset{Offset: 0}
		case "earliest":
			req.Start = &hitch.ClusterControlRequest_Earliest{Earliest: true}
		case "latest":
			req.Start = &hitch.ClusterControlRequest_Latest{Latest: true}
		default:
			return errors.New("missing start position")
		}
		result, err := c.admin.Control(ctx, req)
		if err != nil {
			return fmt.Errorf("create %s partition %d: %w", g.Group, i, err)
		}
		slog.Info("created change subscription", "partition", i, "group", g.Group, "revision", result.GetRevision())
	}
	return nil
}

func validateRoster(consumers []string, principal string) error {
	remaining := 1 << 20
	if len(consumers) > remaining/16 {
		return errors.New("too many projection workers")
	}
	slices.Sort(consumers)
	for i, name := range consumers {
		remaining -= 16 + len(principal) + len(name)
		if remaining < 0 || !document.ValidMessagingName(name) || i > 0 && name == consumers[i-1] {
			return errors.New("invalid or duplicate projection consumer")
		}
	}
	return nil
}

func checkProjection(s *hitch.ClusterInspectResponse, principal string, partitions uint32) error {
	p := s.GetPolicy()
	if !s.GetExists() || s.Partitions != partitions || len(s.Incarnation) == 0 || !p.GetProtected() ||
		len(p.KeyPrefix) != 0 || p.Kind != hitch.ClusterEventKind_EVENT_KIND_UNSPECIFIED || p.MaxNacks != 0 ||
		s.NextOffset > s.EndOffset || s.OldestOffset > s.NextOffset ||
		!slices.Contains(p.Principals, principal) || s.OffsetExpired || s.DeadLetterInfo != nil {
		return errors.New("expected an authorized protected projection group without gaps, selectors or quarantine")
	}
	return nil
}

type roster func(context.Context) ([]string, error)

// Read the CAS vector before discovering membership. A competing plan fences
// stale writes. Re-inspection after a partial plan supplies a new revision above
// every observed assignment. No local epoch counter is needed on restart.
func (c *controller) assign(ctx context.Context, list roster) (result error) {
	start := time.Now()
	defer func() { c.metrics.Scan(start, result) }()
	m := c.settings
	key, err := sdk.NamespaceKeyspace(m.Namespace)
	if err != nil {
		return err
	}
	meta, err := c.admin.TopicMetadata(ctx, key, m.Feed.Topic)
	if err != nil {
		return err
	}
	if meta == nil || meta.Keyspace != key || meta.TopicID != m.Feed.Topic || !document.MatchesLayout(m.Feed.Partitions, m.Feed.Revision(), meta.Partitions, meta.Revision, len(meta.Incarnation) > 0 && (c.incarnation == nil || bytes.Equal(c.incarnation, meta.Incarnation))) {
		return document.ErrChangeFeedNotReady
	}
	c.incarnation = bytes.Clone(meta.Incarnation)
	plan := hitch.RebalancePlan{RoutingRevision: meta.Revision, Keyspace: key, TopicID: m.Feed.Topic, Group: document.ProjectionGroup}
	inspect := func(ctx context.Context, i uint32) (*hitch.ClusterInspectResponse, error) {
		topic := &hitch.ClusterTopicPartition{Keyspace: plan.Keyspace, TopicId: plan.TopicID, Partition: i}
		s, err := c.admin.Inspect(ctx, topic, plan.Group)
		if err == nil && s.GetRoutingRevision() != plan.RoutingRevision {
			return nil, document.ErrChangeFeedNotReady
		}
		return s, err
	}
	n := m.Feed.Partitions
	var reason string
	consistent := true
	for first := uint32(0); first < n; {
		end := pageEnd(first, n)
		ids := partitions(end - first)
		for j := range ids {
			ids[j] += first
		}
		states, err := scan(ctx, ids, n, m.Principal, &c.incarnation, inspect, c.metrics)
		if err != nil {
			return err
		}
		for j, s := range states {
			i := first + uint32(j)
			plan.ExpectedRevisions = append(plan.ExpectedRevisions, s.Revision)
			r := s.Assignment.GetRevision()
			if i == 0 {
				reason = s.Audit.GetReason()
			}
			if r == 0 || s.Audit.GetAction() != hitch.ClusterControlAction_CONTROL_ACTION_ASSIGN || s.Audit.GetReason() != reason || i != 0 && plan.Revision != r {
				consistent = false
			}
			plan.Revision = max(r, plan.Revision)
		}
		first = end
	}
	consumers, err := list(ctx)
	if err != nil {
		return err
	}
	if err := validateRoster(consumers, m.Principal); err != nil {
		return err
	}
	// The digest of a complete, sorted roster survives controller restart in
	// Hitch's latest audit. It never substitutes for assignment or cursor checks.
	id := sha256.Sum256([]byte(m.Principal + "\x00" + strings.Join(consumers, "\x00")))
	plan.Reason = fmt.Sprintf("Flashlight projection roster %x", id)
	if consistent && reason == plan.Reason {
		return nil
	}
	if plan.Revision == math.MaxUint64 {
		return errors.New("roster revision exhausted")
	}
	plan.Revision++
	plan.ClusterIncarnation = c.incarnation
	for _, name := range consumers {
		plan.Workers = append(plan.Workers, hitch.Worker{Principal: m.Principal, Consumer: name})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	confirmed, err := c.admin.Rebalance(ctx, plan)
	if err == nil && len(confirmed) != int(n) {
		err = errors.New("incomplete assignment confirmation")
	}
	c.metrics.Rebalance(err)
	if connect.CodeOf(err) == connect.CodeAborted || errors.Is(err, hitch.ErrTransactionConflict) {
		// The next pass will validate the pinned cluster before any write.
		err = fmt.Errorf("%w: competing assignment: %w", errRetry, err)
	}
	slog.Info("projection assignment", "roster", plan.Reason, "revision", plan.Revision, "workers", len(consumers), "confirmed", len(confirmed), "partitions", m.Feed.Partitions)
	return err
}
