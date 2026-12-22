package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func rebuildOptions(t *testing.T) RebuildOptions {
	return RebuildOptions{RunID: "maintenance-1", CheckpointFile: filepath.Join(t.TempDir(), "checkpoint")}
}

func TestRebuildThrottlesEachSubdivision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		space, s := projectionFixture(t)
		s.messages = &feedSpace{Space: space}
		for i := range 5 {
			projectionWrite(t, s, putOrder(fmt.Sprint(i), "open", ""))
		}
		config := governor.DefaultConfig()
		config.BatchKeys, config.MinInterval = 2, 5*time.Millisecond
		gate, err := governor.New(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		s.ConfigureProjection(gate, nil)
		start, before := time.Now(), space.Attempts()
		var done RebuildProgress
		if err := s.Rebuild(t.Context(), RebuildOptions{Progress: func(p RebuildProgress) { done = p }}); err != nil {
			t.Fatal(err)
		}
		if calls := space.Attempts() - before; calls != 3 || time.Since(start) < 2*config.MinInterval {
			t.Fatalf("five keys took %d attempts in %s", calls, time.Since(start))
		}
		if !done.Done || done.Pages != 1 || done.Records != 5 {
			t.Fatalf("expected a single confirmed page, got %v", done)
		}
	})
}

func TestRebuildResumesByPrimaryKeyAcrossCollections(t *testing.T) {
	f := &feedSpace{Space: hitchtest.New()}
	index := projectionIndex("status", "status")
	other := index
	other.Collection = "z"
	feed := &document.ChangeFeed{Topic: "changes", Partitions: 1, Collections: []string{"z", "orders"}}
	if err := Initialize(t.Context(), f, []document.IndexDefinition{other, index}, feed); err != nil {
		t.Fatal(err)
	}
	s := openFixture(t, f)
	s.messages = f
	// The checkpoint after "a" must retain "aa". A deletion marker
	// counts toward progress, even though it produces no covering row.
	for _, name := range []string{"0", "1", "2", "3", "4", "5", "6", "a", "aa"} {
		projectionWrite(t, s, putOrder(name, "open", ""))
	}
	z := putOrder("a", "open", "")
	z.Key.Collection = "z"
	projectionWrite(t, s, z, document.Operation{Kind: document.Delete, Key: putOrder("3", "", "").Key})
	start := f.applied
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opts := rebuildOptions(t)
	var progress []RebuildProgress
	opts.Progress = func(p RebuildProgress) {
		progress = append(progress, p)
		cancel()
	}
	if err := s.Rebuild(ctx, opts); !errors.Is(err, context.Canceled) || f.applied != start+1 {
		t.Fatalf("expected one guarded page before interruption, got %d attempts, %v", f.applied-start, err)
	}
	first := RebuildProgress{Collection: "orders", Pages: 1, Records: 8}
	if !slices.Equal(progress, []RebuildProgress{first}) {
		t.Fatal(progress)
	}
	checkProjection(t, s, "open", 7)
	if info, err := os.Stat(opts.CheckpointFile); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private file: %v, %v", info, err)
	}
	if err := s.Rebuild(t.Context(), opts); !errors.Is(err, os.ErrExist) {
		t.Fatalf("fresh run replaced an existing file: %v", err)
	}
	resumed := openFixture(t, f)
	resumed.messages = f
	opts.Resume = true
	progress = nil
	opts.Progress = func(p RebuildProgress) { progress = append(progress, p) }
	if err := resumed.Rebuild(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	final := RebuildProgress{Collection: "z", Pages: 3, Records: 10, Done: true}
	want := []RebuildProgress{first, {Collection: "orders", Pages: 2, Records: 9}, {Collection: "z", Pages: 3, Records: 10}, final}
	if !slices.Equal(progress, want) || f.applied != start+3 {
		t.Fatalf("progress %v, guarded attempts %d", progress, f.applied-start)
	}
	checkProjection(t, resumed, "open", 8)
	q := tupleQuery("status", "open")
	q.Collection = "z"
	if n, err := resumed.Count(t.Context(), q); err != nil || n != 1 {
		t.Fatalf("later collection count %d, %v", n, err)
	}
	progress = nil
	if err := resumed.Rebuild(t.Context(), opts); err != nil || !slices.Equal(progress, []RebuildProgress{final}) ||
		f.applied != start+3 || f.opens != 0 || f.acks != 0 {
		t.Fatalf("completed resume mutated state: %v, %v", progress, err)
	}
}

func TestRebuildUnknownSubdivisionPreservesCheckpoint(t *testing.T) {
	var extra []document.IndexDefinition
	for i := 1; i < document.MaxIndexes; i++ {
		extra = append(extra, projectionIndex(fmt.Sprintf("status%d", i), "status"))
	}
	space, s := projectionFixture(t, extra...)
	for i := range rebuildPageSize {
		projectionWrite(t, s, putOrder(fmt.Sprint(i), fmt.Sprint(i), ""))
	}
	f := &feedSpace{Space: space, unknownAt: 2}
	s = openFixture(t, f)
	s.messages = f
	opts := rebuildOptions(t)
	if err := s.Rebuild(t.Context(), opts); !errors.Is(err, document.ErrUnknownCommit) || f.applied != 2 {
		t.Fatalf("unknown subdivision after %d attempts: %v", f.applied, err)
	}
	var cp rebuildCheckpoint
	if err := cp.load(opts.CheckpointFile); err != nil || cp.Records != 0 || cp.LastID != "" || cp.Done {
		t.Fatalf("advanced past ambiguous page: %v, %v", cp.RebuildProgress, err)
	}
	opts.Resume = true
	if err := s.Rebuild(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	for i := range rebuildPageSize {
		checkProjection(t, s, fmt.Sprint(i), 1)
	}
	if f.opens != 0 || f.acks != 0 {
		t.Fatal("rebuild touched subscription progress")
	}
}

func TestRebuildRejectsInvalidCheckpoint(t *testing.T) {
	f, s, _ := feedFixture(t)
	opts := rebuildOptions(t)
	ctx := t.Context()
	for _, invalid := range []RebuildOptions{
		{RunID: opts.RunID}, {Resume: true}, {CheckpointFile: opts.CheckpointFile},
		{RunID: "invalid id", CheckpointFile: opts.CheckpointFile},
		{RunID: opts.RunID, CheckpointFile: opts.CheckpointFile, Resume: true},
	} {
		if err := s.Rebuild(ctx, invalid); err == nil {
			t.Fatal("accepted invalid options or missing file")
		}
	}
	if err := s.Rebuild(ctx, opts); err != nil {
		t.Fatal(err)
	}
	opts.Resume = true
	var cp rebuildCheckpoint
	if err := cp.load(opts.CheckpointFile); err != nil {
		t.Fatal(err)
	}
	before := f.applied
	reject := func() {
		t.Helper()
		if err := s.Rebuild(ctx, opts); err == nil || f.applied != before {
			t.Fatalf("bad checkpoint: error %v, additional attempts %d", err, f.applied-before)
		}
	}
	f.state = &hitch.ClusterInspectResponse{Exists: true, Partitions: 1, Incarnation: []byte("restored")}
	reject()
	f.state = nil
	for _, mutate := range []func(*rebuildCheckpoint){
		func(c *rebuildCheckpoint) { c.Scope.Keyspace = "other" },
		func(c *rebuildCheckpoint) { c.Scope.Manifest[0]++ },
		func(c *rebuildCheckpoint) { c.Scope.RunID = "another-run" },
		func(c *rebuildCheckpoint) { c.Scope.Format++ },
		func(c *rebuildCheckpoint) { c.Collection = "missing" },
		func(c *rebuildCheckpoint) { c.LastID = "" },
		func(c *rebuildCheckpoint) { c.Pages = 0 },
		func(c *rebuildCheckpoint) { c.Records = 9 },
	} {
		bad := cp
		mutate(&bad)
		if err := bad.save(opts.CheckpointFile, false); err != nil {
			t.Fatal(err)
		}
		reject()
	}
	data, err := cp.encode()
	if err != nil {
		t.Fatal(err)
	}
	data[0]++
	for _, damaged := range [][]byte{data, data[:len(data)/2], bytes.Repeat([]byte{1}, 2049)} {
		if err := os.WriteFile(opts.CheckpointFile, damaged, 0600); err != nil {
			t.Fatal(err)
		}
		reject()
	}
	if err := cp.save(opts.CheckpointFile, false); err != nil {
		t.Fatal(err)
	}
	link := opts.CheckpointFile + ".link"
	if err := os.Symlink(opts.CheckpointFile, link); err != nil {
		t.Fatal(err)
	}
	path := opts.CheckpointFile
	opts.CheckpointFile = link
	reject()
	opts.CheckpointFile = path
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	reject()
}

type rebuildScan struct {
	Keyspace
	scan func(*hitch.ScanRequest) *hitch.ScanResponse
}

func (s rebuildScan) Scan(_ context.Context, req *hitch.ScanRequest) (*hitch.ScanResponse, error) {
	return s.scan(req), nil
}

func TestRebuildValidatesPagesBeforeApplying(t *testing.T) {
	space, s := projectionFixture(t)
	a := &hitch.Record{Key: storageKey(document.Key{Collection: "orders", ID: "a"})}
	b := &hitch.Record{Key: storageKey(document.Key{Collection: "orders", ID: "b"})}
	for _, bad := range []*hitch.ScanResponse{
		nil, {Records: []*hitch.Record{nil}}, {Records: []*hitch.Record{b, a}},
		{Records: []*hitch.Record{a, a}}, {Records: make([]*hitch.Record, rebuildPageSize+1)},
		{Records: []*hitch.Record{{Key: storageKey(document.Key{Collection: "other", ID: "a"})}}},
		{NextPageToken: []byte("next")},
	} {
		before := space.Attempts()
		s.space = rebuildScan{space, func(req *hitch.ScanRequest) *hitch.ScanResponse {
			if len(req.PageToken) == 0 {
				return &hitch.ScanResponse{NextPageToken: []byte("next")}
			}
			return bad
		}}
		if err := s.Rebuild(t.Context(), RebuildOptions{}); err == nil || before != space.Attempts() {
			t.Fatalf("accepted invalid page %v", bad)
		}
	}
}

type layoutFixture struct {
	*feedSpace
	calls        int
	invalidateAt int
}

func (f *layoutFixture) Inspect(ctx context.Context, sub hitch.Subscription) (*hitch.ClusterInspectResponse, error) {
	s, err := f.feedSpace.Inspect(ctx, sub)
	s.Partitions = 257
	f.calls++
	if f.calls == f.invalidateAt {
		s.Partitions++
	}
	return s, err
}

func TestRebuildLayout(t *testing.T) {
	for _, at := range []int{257, 514} {
		f, s, _ := feedFixture(t)
		s.feed.Partitions = 257
		obs := &layoutFixture{feedSpace: f, invalidateAt: at}
		s.messages = obs
		opts := rebuildOptions(t)
		opts.Progress = func(p RebuildProgress) {
			if p.Done {
				t.Fatal("marked an incomplete layout done")
			}
		}
		if err := s.Rebuild(t.Context(), opts); !errors.Is(err, document.ErrChangeFeedNotReady) || obs.calls != at {
			t.Fatal(at, err, obs.calls)
		}
	}
}
