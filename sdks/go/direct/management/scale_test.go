package management

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	hitch "github.com/anaregdesign/hitch/sdk"
)

func readRoster(status int, r io.Reader) ([]string, error) {
	return discoverPages(func(token string) (*podPage, error) {
		if token != "" {
			return nil, errors.New("missing continuation page")
		}
		return podResponse(status, r)
	})
}
func readyWorkers(r io.Reader) ([]string, error) { return readRoster(200, r) }

func TestScaleRoster(t *testing.T) {
	page := func(start, count int, version, next string) *podPage {
		rows := make([]string, count)
		for i := range rows {
			rows[i] = fmt.Sprintf(`{"metadata":{"uid":"p-%d"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}}`, i+start)
		}
		p, err := decodePage(strings.NewReader(fmt.Sprintf(`{"kind":"PodList","metadata":{"resourceVersion":"%s","continue":"%s"},"items":[%s]}`, version, next, strings.Join(rows, ","))))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := page(0, 256, "1", "next")
	for i, tail := range []*podPage{page(256, 1, "1", ""), page(255, 1, "1", ""), page(256, 1, "2", ""), page(256, 1, "1", "next"), nil} {
		workers, err := discoverPages(func(token string) (*podPage, error) {
			if token == "" {
				return first, nil
			}
			if token != "next" {
				t.Fatal(token)
			}
			if tail == nil {
				return podResponse(410, nil)
			}
			return tail, nil
		})
		if i == 0 {
			if err != nil || len(workers) != 257 || validateRoster(workers, "projector") != nil {
				t.Fatal(len(workers), err)
			}
		} else if err == nil || workers != nil || (tail == nil && !temporary(err)) {
			t.Fatal(i, workers, err)
		}
	}
}

func TestScaleLayout(t *testing.T) {
	m := settings()
	m.Feed.Partitions = 257
	m.Workers = nil
	a := &fakeAdmin{}
	for i := range 257 {
		s := projectionState()
		s.Partitions = 257
		s.Revision = uint64(i)
		a.states = append(a.states, s)
		m.Workers = append(m.Workers, fmt.Sprintf("slot-%03d", i))
	}
	run := func() error { return Manage(context.Background(), m, a, nil) }
	for _, bad := range []func(*hitch.ClusterInspectResponse){
		func(s *hitch.ClusterInspectResponse) { s.RoutingRevision++ },
		func(s *hitch.ClusterInspectResponse) { s.Incarnation = []byte("other") },
		func(s *hitch.ClusterInspectResponse) { s.Exists = false },
		func(s *hitch.ClusterInspectResponse) { s.Policy.Principals = nil },
		func(s *hitch.ClusterInspectResponse) { s.Partitions++ },
	} {
		s := projectionState()
		s.Partitions = 257
		s.Revision = 256
		a.states[256] = s
		bad(s)
		if run() == nil || len(a.plans) != 0 {
			t.Fatal("admitted incomplete layout")
		}
	}
	a.states[256].Partitions = 257
	if err := run(); err != nil || len(a.plans) != 1 || a.plans[0].RoutingRevision != 1 || len(a.plans[0].Workers) != 257 || a.plans[0].ExpectedRevisions[256] != 256 {
		t.Fatal("failed full assignment", err)
	}
	m.Workers = []string{}
	if err := run(); err != nil || a.states[256].Assignment.Consumer != "" {
		t.Fatal("failed park", err)
	}
}
