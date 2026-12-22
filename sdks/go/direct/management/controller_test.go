package management

import (
	"bytes"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

type fakeAdmin struct {
	mu        sync.Mutex
	states    []*hitch.ClusterInspectResponse
	plans     []hitch.RebalancePlan
	creates   []*hitch.ClusterControlRequest
	interrupt bool
}

func projectionState() *hitch.ClusterInspectResponse {
	return &hitch.ClusterInspectResponse{RoutingRevision: 1, Partitions: 2, Exists: true, Incarnation: []byte("live"), Policy: &hitch.ClusterSubscriptionPolicy{Protected: true, Principals: []string{"projector"}}}
}

func (a *fakeAdmin) TopicMetadata(_ context.Context, key, topic string) (*hitch.TopicMetadata, error) {
	return &hitch.TopicMetadata{Keyspace: key, TopicID: topic, Revision: 1, Incarnation: []byte("live"), Partitions: uint32(len(a.states))}, nil
}
func (a *fakeAdmin) Inspect(_ context.Context, t *hitch.ClusterTopicPartition, _ string) (*hitch.ClusterInspectResponse, error) {
	return a.states[t.Partition], nil
}

func (a *fakeAdmin) Control(_ context.Context, q *hitch.ClusterControlRequest) (*hitch.ClusterControlResponse, error) {
	s := a.states[q.Topic.Partition]
	if q.Action != hitch.ClusterControlAction_CONTROL_ACTION_CREATE || s.Exists || q.ExpectedRevision != s.Revision || !bytes.Equal(q.ExpectedIncarnation, s.Incarnation) {
		return nil, errors.New("unexpected control")
	}
	a.creates = append(a.creates, q)
	s.Exists, s.Policy, s.Revision = true, q.Policy, 1
	return &hitch.ClusterControlResponse{Revision: 1}, nil
}

// The SDK owns the winner function. This fake exposes only the assignment
// revision and the confirmed prefix from a partially successful plan.
func (a *fakeAdmin) Rebalance(_ context.Context, p hitch.RebalancePlan) ([]*hitch.ClusterControlResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plans = append(a.plans, p)
	var done []*hitch.ClusterControlResponse
	for i, s := range a.states {
		if a.interrupt && i == 1 {
			return done, errors.New("lost assignment reply")
		}
		if p.ExpectedRevisions[i] != s.Revision || p.Revision <= s.Assignment.GetRevision() || !bytes.Equal(s.Incarnation, p.ClusterIncarnation) {
			return done, errors.New("stale plan")
		}
		var assigned hitch.Worker
		if len(p.Workers) > 0 {
			assigned = p.Workers[i%len(p.Workers)]
		}
		if s.Assignment.GetConsumer() != assigned.Consumer || s.Assignment.GetPrincipal() != assigned.Principal {
			s.Generation++
		}
		s.Assignment = &hitch.ClusterAssignment{Revision: p.Revision, Consumer: assigned.Consumer, Principal: assigned.Principal}
		s.Revision++
		s.Audit = &hitch.ClusterControlAudit{Reason: p.Reason, Action: hitch.ClusterControlAction_CONTROL_ACTION_ASSIGN, Revision: s.Revision}
		done = append(done, &hitch.ClusterControlResponse{Revision: s.Revision})
	}
	return done, nil
}

func settings() Config {
	return Config{Namespace: "space", Feed: &document.ChangeFeed{Topic: "changes", Partitions: 2, Collections: []string{"orders"}}, Principal: "projector", Workers: []string{"pod-b", "pod-a"}}
}

func TestReconcileAfterPartialAssignmentAndControllerRestart(t *testing.T) {
	a := &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}, interrupt: true}
	m := settings()
	if Manage(t.Context(), m, a, nil) == nil {
		t.Fatal("partial assignment reported as complete")
	}
	a.interrupt = false
	if err := Manage(t.Context(), m, a, nil); err != nil {
		t.Fatal(err)
	}
	if got := a.plans[1]; got.Revision != 2 || !slices.Equal(got.ExpectedRevisions, []uint64{1, 0}) || got.Group != document.ProjectionGroup || len(got.Workers) != 2 {
		t.Fatalf("plan %+v", got)
	}
	m.Workers = []string{"pod-a", "pod-b"}
	if err := Manage(t.Context(), m, a, nil); err != nil || len(a.plans) != 2 {
		t.Fatalf("stable roster rewritten: %v", err)
	}
	m.Workers = []string{}
	if err := Manage(t.Context(), m, a, nil); err != nil || len(a.plans) != 3 || len(a.plans[2].Workers) != 0 {
		t.Fatalf("park empty roster: %v", err)
	}
}

func TestRebalanceFailsClosed(t *testing.T) {
	for reason, mutate := range map[string]func(*hitch.ClusterInspectResponse){
		"incarnation": func(s *hitch.ClusterInspectResponse) { s.Incarnation = []byte("restored") },
		"count":       func(s *hitch.ClusterInspectResponse) { s.Partitions = 1 },
		"expired":     func(s *hitch.ClusterInspectResponse) { s.OffsetExpired = true },
		"replay":      func(s *hitch.ClusterInspectResponse) { s.Policy.Protected = false },
		"selector":    func(s *hitch.ClusterInspectResponse) { s.Policy.KeyPrefix = []byte{1} },
		"quarantine":  func(s *hitch.ClusterInspectResponse) { s.Policy.MaxNacks = 1 },
		"revision": func(s *hitch.ClusterInspectResponse) {
			s.Assignment = &hitch.ClusterAssignment{Revision: math.MaxUint64}
		},
	} {
		t.Run(reason, func(t *testing.T) {
			a := &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}}
			mutate(a.states[1])
			if Manage(t.Context(), settings(), a, nil) == nil || len(a.plans) != 0 {
				t.Fatal("invalid roster or policy accepted")
			}
		})
	}
	a := &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}}
	c := controller{admin: a, settings: settings()}
	if c.assign(t.Context(), func(context.Context) ([]string, error) { return nil, errors.New("list failed") }) == nil || len(a.plans) != 0 {
		t.Fatal("failed observation parked workers")
	}
	for _, names := range [][]string{{"a", "a"}, {"bad id"}, make([]string, 257)} {
		if validateRoster(names, "projector") == nil {
			t.Fatalf("accepted roster size %d", len(names))
		}
	}
}

func TestExternalGroupPolicyDoesNotResetExistingProgress(t *testing.T) {
	for _, retention := range []string{"replay", "protected"} {
		a := &fakeAdmin{states: []*hitch.ClusterInspectResponse{{RoutingRevision: 1, Incarnation: []byte("live"), Partitions: 2}, {RoutingRevision: 1, Incarnation: []byte("live"), Partitions: 2}}}
		m := settings()
		m.Principal, m.Workers = "", nil
		m.Groups = []ExternalGroup{{Group: "external", Principal: "reader", Collection: "orders", Retention: retention, Start: "earliest"}}
		for range 2 {
			if err := Manage(t.Context(), m, a, nil); err != nil {
				t.Fatal(err)
			}
		}
		if len(a.creates) != 2 {
			t.Fatal("group progress reset")
		}
		for _, r := range a.creates {
			expected := &hitch.ClusterSubscriptionPolicy{Protected: retention == "protected", Principals: []string{"reader"}, Kind: hitch.ClusterEventKind_EVENT_KIND_PUBLICATION, KeyPrefix: []byte("\x01\x06orders")}
			if !r.GetEarliest() || !proto.Equal(expected, r.Policy) {
				t.Fatalf("wrong policy %+v", r)
			}
		}
		a.states[0].Policy.KeyPrefix = nil
		if Manage(t.Context(), m, a, nil) == nil {
			t.Fatal("conflicting policy accepted")
		}
		a.states[0].Exists = false
		if Manage(t.Context(), m, a, nil) == nil {
			t.Fatal("tombstone recreated")
		}
	}
}

func TestReadyWorkersRequiresCompleteObservation(t *testing.T) {
	const input = `{"kind":"PodList","metadata":{"resourceVersion":"abc"},"items":[
		{"metadata":{"uid":"ready"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}},
		{"metadata":{"uid":"dying","deletionTimestamp":"now"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}},
		{"metadata":{"uid":"waiting"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"False"}]}}]}`
	names, err := readyWorkers(strings.NewReader(input))
	if err != nil || !slices.Equal(names, []string{"ready"}) {
		t.Fatalf("workers %v, %v", names, err)
	}
	for _, body := range []string{input + "…", strings.Replace(input, `"abc"`, `"abc","continue":"page"`, 1), `{}`, `{"kind":"PodList","metadata":{"resourceVersion":"a"}}`, strings.Repeat(" ", 8<<20) + input} {
		if _, err := readyWorkers(strings.NewReader(body)); err == nil {
			t.Fatal("invalid discovery treated as a real roster")
		}
	}
}
