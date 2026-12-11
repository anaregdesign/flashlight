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

	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	"google.golang.org/protobuf/proto"
)

type Space struct {
	mu       sync.Mutex
	records  map[string]*kv.Record
	revision uint64
	attempts int
}

func New() *Space { return &Space{records: make(map[string]*kv.Record)} }

func (*Space) Name() string { return "test" }

func (s *Space) Attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

func (s *Space) Get(ctx context.Context, req *kv.GetRequest) (*kv.GetResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &kv.GetResponse{Record: proto.CloneOf(s.records[string(req.Key)])}, ctx.Err()
}

func (s *Space) BatchGetKeys(ctx context.Context, keys [][]byte) ([]*kv.BatchGetResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	results := make([]*kv.BatchGetResult, len(keys))
	for i, key := range keys {
		results[i] = &kv.BatchGetResult{Record: proto.CloneOf(s.records[string(key)])}
	}
	return results, ctx.Err()
}

func (s *Space) Scan(ctx context.Context, req *kv.ScanRequest) (*kv.ScanResponse, error) {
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
	resp := new(kv.ScanResponse)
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

func (s *Space) Apply(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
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
		case *kv.Check_Revision:
			ok = rec != nil && bytes.Equal(rec.Revision, condition.Revision)
		case *kv.Check_Existence:
			ok = (rec == nil && condition.Existence == kv.Existence_EXISTENCE_ABSENT) ||
				(rec != nil && condition.Existence == kv.Existence_EXISTENCE_PRESENT)
		}
		if !ok {
			return &kv.ApplyResponse{Result: &kv.ApplyResponse_ConditionFailed{
				ConditionFailed: &kv.ConditionFailed{CheckIndex: uint32(i)}}}, nil
		}
	}
	s.revision++
	revision := binary.BigEndian.AppendUint64(nil, s.revision)
	applied := new(kv.Applied)
	for _, mutation := range req.Mutations {
		key := string(mutation.Key)
		switch operation := mutation.Operation.(type) {
		case *kv.Mutation_PutValue:
			s.records[key] = &kv.Record{Key: bytes.Clone(mutation.Key), Value: bytes.Clone(operation.PutValue), Revision: revision}
			applied.Revision = revision
		case *kv.Mutation_Delete:
			delete(s.records, key)
		}
	}
	return &kv.ApplyResponse{Result: &kv.ApplyResponse_Applied{Applied: applied}}, nil
}
