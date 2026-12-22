package hitchstore

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type ttlSpace struct {
	*hitchtest.Space
	scan    func(*hitch.ScanRequest) (*hitch.ScanResponse, error)
	before  func()
	outcome string
	submits int
	notices int
}

func (f *ttlSpace) Scan(ctx context.Context, req *hitch.ScanRequest) (*hitch.ScanResponse, error) {
	if f.scan != nil {
		return f.scan(req)
	}
	return f.Space.Scan(ctx, req)
}

func (f *ttlSpace) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	f.submits++
	if f.before != nil {
		f.before()
	}
	if f.outcome == "aborted" {
		return nil, hitch.ErrUnknownCommit
	}
	response, err := f.Space.Apply(ctx, req)
	if err == nil && response.GetApplied() != nil {
		for _, p := range req.Publications {
			if len(p.Payload) == 9 && p.Payload[0] == 1 {
				f.notices++
			}
		}
		if f.outcome == "lost" {
			return nil, hitch.ErrUnknownCommit
		}
	}
	return response, err
}

func ttlFixture(t *testing.T) (*ttlSpace, *Store) {
	t.Helper()
	space := &ttlSpace{Space: hitchtest.New()}
	index := document.IndexDefinition{Collection: "orders", Name: "by_status", Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}}}
	feed := &document.ChangeFeed{Topic: "changes", Collections: []string{"orders"}, Partitions: 1}
	if err := Initialize(t.Context(), space, []document.IndexDefinition{index}, feed, "orders"); err != nil {
		t.Fatal(err)
	}
	return space, openFixture(t, space)
}

func ttlPut(id string, deadline document.UpdateTime) document.Operation {
	op := putOrder(id, "open", "")
	op.ExpireTime = &deadline
	return op
}

func mustWriteTTL(t *testing.T, s *Store, ops ...document.Operation) {
	t.Helper()
	if _, err := s.Apply(t.Context(), ops); err != nil {
		t.Fatal(err)
	}
}

var ttlOracle = flag.String("ttl-oracle", "", "Lean DocumentTTL trace file")

func TestDocumentTTLOracle(t *testing.T) {
	if *ttlOracle == "" {
		t.Skip("run scripts/check-ttl.sh")
	}
	f, err := os.Open(*ttlOracle)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if seen[line] {
			t.Fatal("duplicate case", line)
		}
		seen[line] = true
		compareTTL(t, line)
	}
	if err := scanner.Err(); err != nil || len(seen) != 5760 {
		t.Fatalf("got %d TTL cases: %v", len(seen), err)
	}
	t.Logf("matched %d Lean DocumentTTL cases", len(seen))
}

// Feed real Put/Delete operations and one stale Scan to the Go collector.
// The oracle observes submissions, error class, primary version, marker,
// covering entry and committed Delete publication separately.
func compareTTL(t *testing.T, line string) {
	t.Helper()
	var expiry, edit, outcome string
	var scan, validation, version int64
	var submitted, live, notice bool
	var entries int
	if n, err := fmt.Sscan(line, &expiry, &scan, &edit, &validation, &outcome, &submitted, &live, &version, &entries, &notice); err != nil || n != 10 {
		t.Fatal(line, err)
	}
	ctx := t.Context()
	f, s := ttlFixture(t)
	op := putOrder("a", "open", "")
	if expiry != "-" {
		d, err := strconv.ParseInt(expiry, 10, 64)
		if err != nil {
			t.Fatal(line, err)
		}
		op = ttlPut("a", document.UpdateTime(d))
	}
	s.now = func() time.Time { return time.UnixMicro(2) }
	mustWriteTTL(t, s, op)
	prefix := collectionPrefix("orders")
	page, err := s.firstScanPage(ctx, prefix, prefixEnd(prefix), 1)
	if err != nil {
		t.Fatal(err)
	}
	f.scan = func(*hitch.ScanRequest) (*hitch.ScanResponse, error) { return page, nil }
	s.now = func() time.Time { return time.UnixMicro(3) }
	switch edit {
	case "same":
	case "renew":
		mustWriteTTL(t, s, ttlPut("a", 20))
	case "clear":
		mustWriteTTL(t, s, putOrder("a", "open", ""))
	case "delete", "recreate":
		mustWriteTTL(t, s, document.Operation{Kind: document.Delete, Key: op.Key})
		if edit == "recreate" {
			s.now = func() time.Time { return time.UnixMicro(1) }
			mustWriteTTL(t, s, op)
		}
	default:
		t.Fatal(line)
	}
	f.submits, f.notices, f.outcome = 0, 0, outcome
	s.now = func() time.Time { now := time.UnixMicro(scan); scan = validation; return now }
	err = s.TTLCollectors()[0].Pass(ctx, 1)
	wantUnknown := submitted && outcome != "ok"
	if (err != nil) != wantUnknown || errors.Is(err, document.ErrUnknownCommit) != wantUnknown || (f.submits == 1) != submitted || f.submits > 1 || (f.notices == 1) != notice || f.notices > 1 {
		t.Fatalf("%s: submissions=%d notices=%d err=%v", line, f.submits, f.notices, err)
	}
	f.scan = nil
	key := storageKey(op.Key)
	record, err := f.Get(ctx, &hitch.GetRequest{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	row, err := decodeRow(record.GetRecord(), op.Key, key)
	if err != nil || (row.live != nil) != live || int64(row.last) != version {
		t.Fatalf("%s: after = %+v err=%v", line, row, err)
	}
	q, err := document.NewService("test", s).Query(ctx, document.Query{Collection: "orders", Index: "by_status", EqualPrefix: []document.Scalar{{Type: document.StringField, String: "open"}}}, nil)
	if err != nil || len(q.Documents) != entries {
		t.Fatalf("%s: entries=%d err=%v", line, len(q.Documents), err)
	}
}

func TestTTLFences(t *testing.T) {
	for _, mode := range []string{"changed policy", "rewritten manifest", "renewal", "collector", "stale primary", "wrong deadline"} {
		t.Run(mode, func(t *testing.T) {
			f, s := ttlFixture(t)
			ctx := t.Context()
			peer := openFixture(t, f.Space)
			op := ttlPut("a", 1)
			mustWriteTTL(t, peer, op)
			replaceManifest := func(data []byte) {
				_, err := f.Space.Apply(ctx, &hitch.ApplyRequest{Keyspace: f.Name(), Mutations: []*hitch.Mutation{hitch.PutMutation(catalogKey, data)}})
				if err != nil {
					t.Fatal(err)
				}
			}
			f.submits = 0
			cursor := s.TTLCollectors()[0]
			switch mode {
			case "changed policy":
				replaceManifest([]byte("invalid"))
			case "rewritten manifest":
				f.before = func() { replaceManifest(s.catalog) }
			case "renewal":
				f.before = func() { mustWriteTTL(t, peer, ttlPut("a", 2)) }
			case "collector":
				f.before = func() {
					if err := peer.TTLCollectors()[0].Pass(ctx, 1); err != nil {
						t.Fatal(err)
					}
				}
			case "stale primary":
				stale, err := f.Space.BatchGetKeys(ctx, [][]byte{storageKey(op.Key), catalogKey})
				if err != nil {
					t.Fatal(err)
				}
				s.space = hookedSpace{Keyspace: f, read: func(context.Context, [][]byte) ([]*hitch.BatchGetResult, error) {
					mustWriteTTL(t, peer, ttlPut("a", 3))
					return stale, nil
				}}
			case "wrong deadline":
				current, err := peer.Get(ctx, op.Key)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.reclaim(ctx, op.Key, document.UpdateTime(current.UpdateTime.AsTime().UnixMicro()), 2); err != nil || f.submits != 0 {
					t.Fatal("mismatched deadline", err)
				}
				return
			}
			err := cursor.Pass(ctx, 1)
			if mode == "changed policy" {
				if !errors.Is(err, errPolicyChanged) || cursor.after != nil || f.submits != 0 {
					t.Fatal("wrong scope", err)
				}
			} else if err != nil || f.submits != 1 {
				t.Fatalf("attempts=%d err=%v", f.submits, err)
			}
			_, err = peer.Get(ctx, op.Key)
			if (mode == "collector" && !errors.Is(err, document.ErrNotFound)) || (mode != "collector" && err != nil) || f.notices != 0 {
				t.Fatalf("unfenced Delete: %v", err)
			}
		})
	}
}

func TestTTLWalk(t *testing.T) {
	f, s := ttlFixture(t)
	ctx := t.Context()
	mustWriteTTL(t, s, ttlPut("b", 0), putOrder("c", "open", ""), ttlPut("d", 0))
	mustWriteTTL(t, s, document.Operation{Kind: document.Delete, Key: ttlPut("b", 0).Key})
	cursor := s.TTLCollectors()[0]
	for _, n := range []uint32{0, 129} {
		if err := cursor.Pass(ctx, n); !errors.Is(err, document.ErrInvalidArgument) {
			t.Fatal("bad budget accepted")
		}
	}
	f.scan = func(*hitch.ScanRequest) (*hitch.ScanResponse, error) {
		return &hitch.ScanResponse{NextPageToken: []byte("next")}, nil
	}
	pass := func() {
		t.Helper()
		if err := cursor.Pass(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	pass()
	f.scan = func(req *hitch.ScanRequest) (*hitch.ScanResponse, error) {
		if string(req.PageToken) != "next" {
			t.Fatal("empty transport page treated as end")
		}
		req.PageToken = nil
		return f.Space.Scan(ctx, req)
	}
	f.submits = 0
	pass()
	f.scan = nil
	if !bytes.Equal(cursor.after, storageKey(putOrder("b", "", "").Key)) {
		t.Fatal("skipped marker")
	}
	mustWriteTTL(t, s, ttlPut("a", 0))
	pass()
	if !bytes.Equal(cursor.after, storageKey(putOrder("c", "", "").Key)) || f.submits != 1 {
		t.Fatal("unselected row did not consume budget")
	}
	pass()
	if cursor.after != nil || f.submits != 2 {
		t.Fatal("did not wrap")
	}
	pass()
	if _, err := s.Get(ctx, ttlPut("a", 0).Key); !errors.Is(err, document.ErrNotFound) {
		t.Fatal("missed late insertion")
	}
}
