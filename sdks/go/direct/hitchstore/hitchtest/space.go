// Package hitchtest supplies a single-cut in-memory Hitch double for Go tests.
// Only external integration tests exercise true replica and shard behavior.
package hitchtest

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"sync"

	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

type Space struct {
	mu       sync.Mutex
	records  map[string]*hitch.Record
	revision uint64
	attempts int
}

func New() *Space { return &Space{records: make(map[string]*hitch.Record)} }

func (*Space) Name() string { return "flashlight.test" }

func (s *Space) Attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

func (s *Space) Get(ctx context.Context, req *hitch.GetRequest) (*hitch.GetResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &hitch.GetResponse{Record: proto.CloneOf(s.records[string(req.Key)])}, ctx.Err()
}

func (s *Space) BatchGetKeys(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	results := make([]*hitch.BatchGetResult, len(keys))
	for i, key := range keys {
		results[i] = &hitch.BatchGetResult{Record: proto.CloneOf(s.records[string(key)])}
	}
	return results, ctx.Err()
}

func (s *Space) Scan(ctx context.Context, req *hitch.ScanRequest) (*hitch.ScanResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for key := range s.records {
		if key < string(req.Range.GetStart()) || key <= string(req.PageToken) ||
			len(req.Range.GetEnd()) != 0 && key >= string(req.Range.GetEnd()) {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	resp := new(hitch.ScanResponse)
	for _, key := range keys {
		if len(resp.Records) == int(req.Limit) {
			resp.NextPageToken = resp.Records[len(resp.Records)-1].Key
			break
		}
		record := proto.CloneOf(s.records[key])
		resp.Records = append(resp.Records, record)
	}
	return resp, ctx.Err()
}

func (s *Space) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.attempts++
	if req.Keyspace != s.Name() || len(req.Checks)+len(req.Mutations) > 128 || proto.Size(req) > 4<<20 {
		return nil, errors.New("invalid or oversized Hitch request")
	}
	for i, check := range req.Checks {
		rec := s.records[string(check.Key)]
		var ok bool
		switch condition := check.Condition.(type) {
		case *hitch.Check_Revision:
			ok = rec != nil && bytes.Equal(rec.Revision, condition.Revision)
		case *hitch.Check_Existence:
			ok = (rec == nil && condition.Existence == hitch.Existence_EXISTENCE_ABSENT) ||
				(rec != nil && condition.Existence == hitch.Existence_EXISTENCE_PRESENT)
		}
		if !ok {
			return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_ConditionFailed{
				ConditionFailed: &hitch.ConditionFailed{CheckIndex: uint32(i)}}}, nil
		}
	}
	s.revision++
	revision := binary.BigEndian.AppendUint64(nil, s.revision)
	applied := new(hitch.Applied)
	for _, mutation := range req.Mutations {
		key := string(mutation.Key)
		switch operation := mutation.Operation.(type) {
		case *hitch.Mutation_PutValue:
			s.records[key] = &hitch.Record{Key: bytes.Clone(mutation.Key), Value: bytes.Clone(operation.PutValue), Revision: revision}
			applied.Revision = revision
		case *hitch.Mutation_Delete:
			delete(s.records, key)
		}
	}
	return &hitch.ApplyResponse{Result: &hitch.ApplyResponse_Applied{Applied: applied}}, nil
}
