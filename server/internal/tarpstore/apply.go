package tarpstore

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

// Release the mutation gate between small groups so maintenance can acquire it.
const maxApplyGroup = 8

const (
	applyQueued uint32 = iota
	applyCanceled
	applyPreparing
)

type applyRequest struct {
	ctx        context.Context
	operations []document.Operation
	queued     time.Time
	state      atomic.Uint32
	done       chan applyResult
}

type applyResult struct {
	updateTime *document.UpdateTime
	err        error
}

type applyQueue struct {
	mu       sync.Mutex
	pending  []*applyRequest
	draining bool
}

func (s *Store) Apply(ctx context.Context, operations []document.Operation) (*document.UpdateTime, error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	request := &applyRequest{
		ctx: ctx, operations: operations,
		queued: s.observationStart(), done: make(chan applyResult, 1),
	}
	queue := &s.applyQueue
	queue.mu.Lock()
	queue.pending = append(queue.pending, request)
	if !queue.draining {
		queue.draining = true
		go s.drainApplies()
	}
	queue.mu.Unlock()

	select {
	case result := <-request.done:
		return result.updateTime, result.err
	case <-ctx.Done():
		if request.state.CompareAndSwap(applyQueued, applyCanceled) {
			if queue.remove(request) {
				s.observeApplyQueueWait(request)
			}
			return nil, ctx.Err()
		}
		// A request being prepared may still refer to the caller's operations.
		// The worker checks cancellation again before starting the commit.
		result := <-request.done
		return result.updateTime, result.err
	}
}

func (s *Store) drainApplies() {
	queue := &s.applyQueue
	for {
		queue.mu.Lock()
		if len(queue.pending) == 0 {
			queue.draining = false
			queue.mu.Unlock()
			return
		}
		first := queue.pop()
		queue.mu.Unlock()

		err := s.acquireMutation(first.ctx)
		if err != nil {
			s.observeApplyQueueWait(first)
			first.done <- applyResult{err: err}
			continue
		}
		var group [maxApplyGroup]*applyRequest
		group[0] = first
		requests, stop := s.takeApplyPeers(group[:1])
		if s.observer != nil {
			s.observer.ObserveApplyGroupStop(stop)
		}
		s.applyRequests(requests)
		s.releaseMutation()
	}
}

func (q *applyQueue) pop() *applyRequest {
	request := q.pending[0]
	q.pending[0] = nil
	q.pending = q.pending[1:]
	if len(q.pending) == 0 {
		q.pending = nil
	}
	return request
}

func (q *applyQueue) remove(request *applyRequest) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	index := slices.Index(q.pending, request)
	if index < 0 {
		return false
	}
	q.pending = slices.Delete(q.pending, index, index+1)
	return true
}

func (s *Store) takeApplyPeers(requests []*applyRequest) ([]*applyRequest, string) {
	// Ready index keys include document IDs. An active index build can carry
	// per-request errors across writes and keeps its own commit boundary.
	if s.pendingIndex != nil {
		return requests, "index_build"
	}
	first := requests[0]
	if len(first.operations) == 0 || len(first.operations) > document.MaxOperations {
		return requests, "ineligible"
	}
	queue := &s.applyQueue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	// A canceled caller can reuse its operations after removing its request.
	// Check the already popped first request under the same lock that callers
	// acquire on cancellation before inspecting operation keys.
	if first.state.Load() == applyCanceled {
		return requests, "canceled"
	}
	if len(queue.pending) == 0 {
		return requests, "queue_empty"
	}
	var keyStorage [document.MaxOperations]document.Key
	keys := keyStorage[:0]
	for _, op := range first.operations {
		keys = append(keys, op.Key)
	}
	for len(requests) < cap(requests) {
		if len(queue.pending) == 0 {
			return requests, "queue_empty"
		}
		operations := queue.pending[0].operations
		if len(operations) == 0 {
			return requests, "ineligible_peer"
		}
		if len(operations) > cap(keys)-len(keys) {
			return requests, "operation_limit"
		}
		// Checks are read dependencies. An overlapping request must see all
		// earlier writes and blocks later requests from joining this commit.
		for _, op := range operations {
			if slices.Contains(keys, op.Key) {
				return requests, "key_overlap"
			}
			keys = append(keys, op.Key)
		}
		requests = append(requests, queue.pop())
	}
	return requests, "limit"
}

type batchWriter interface {
	Put(key, value []byte)
	Delete(key []byte)
}

type applyRecord struct {
	key, value []byte
	delete     bool
}

type applyRecords []applyRecord

func (r *applyRecords) Put(key, value []byte) {
	*r = append(*r, applyRecord{key: key, value: value})
}

func (r *applyRecords) Delete(key []byte) {
	*r = append(*r, applyRecord{key: key, delete: true})
}

type applyPlan struct {
	request           *applyRequest
	records           applyRecords
	updateTime        *document.UpdateTime
	documents         int
	pendingIndexError error
}

func (s *Store) observeApplyQueueWait(request *applyRequest) {
	if s.observer != nil {
		s.observer.ObserveApplyWait(time.Since(request.queued))
	}
}

func (s *Store) applyRequests(requests []*applyRequest) {
	for _, request := range requests {
		s.observeApplyQueueWait(request)
	}
	last := s.lastUpdateTime
	var prepared [maxApplyGroup]applyPlan
	plans := prepared[:0]
	for _, request := range requests {
		if !request.state.CompareAndSwap(applyQueued, applyPreparing) || request.ctx.Err() != nil {
			request.done <- applyResult{err: request.ctx.Err()}
			continue
		}
		if s.Fenced() {
			request.done <- applyResult{err: document.ErrUnavailable}
			continue
		}
		started := s.observationStart()
		plan, err := s.prepareApply(request.ctx, request.operations, last)
		s.observePhase("Apply", "prepare", started)
		if err != nil || len(plan.records) == 0 {
			request.done <- applyResult{err: err}
			continue
		}
		plan.request = request
		plans = append(plans, plan)
		if plan.updateTime != nil {
			last = *plan.updateTime
		}
	}
	if len(plans) == 0 {
		return
	}
	s.commitApplyPlans(plans)
}

func (s *Store) applyGroupFits(plans []applyPlan) bool {
	sizer := s.db.WriteBatchSizer()
	if err := sizer.Add(uint64(len(updateTimeKey)), encodedTimeSize); err != nil {
		return false
	}
	for _, plan := range plans {
		for _, record := range plan.records {
			if err := sizer.Add(uint64(len(record.key)), uint64(len(record.value))); err != nil {
				return false
			}
		}
	}
	return true
}

func (s *Store) commitApplyPlans(plans []applyPlan) {
	if len(plans) > 1 && !s.applyGroupFits(plans) {
		s.commitAppliesIndividually(plans)
		return
	}
	commit, err := s.publishApplyPlans(plans)
	if len(commit) > 1 && !s.Fenced() && splittableApplyError(err) {
		// A request may still fit individually after a definite rejection.
		s.commitAppliesIndividually(commit)
		return
	}
	for _, plan := range commit {
		finishApply(plan, err)
	}
}

func splittableApplyError(err error) bool {
	// A filesystem or quota failure during I/O can already have made the
	// writer unhealthy. Only a pre-write capacity refusal can be split.
	return errors.Is(err, tarp.ErrTooLarge) || (errors.Is(err, tarp.ErrNoSpace) &&
		!errors.Is(err, syscall.ENOSPC) && !errors.Is(err, syscall.EDQUOT))
}

func (s *Store) commitAppliesIndividually(plans []applyPlan) {
	for i := range plans {
		commit, err := s.publishApplyPlans(plans[i : i+1])
		if len(commit) != 0 {
			finishApply(commit[0], err)
		}
	}
}

func finishApply(plan applyPlan, err error) {
	if err != nil {
		plan.request.done <- applyResult{err: err}
		return
	}
	plan.request.done <- applyResult{updateTime: plan.updateTime}
}

func (s *Store) publishApplyPlans(plans []applyPlan) ([]applyPlan, error) {
	for len(plans) > 0 {
		started := s.observationStart()
		var batch tarp.WriteBatch
		last, documents := packApplyPlans(&batch, plans)
		s.observePhase("Apply", "pack_commit", started)
		// Copying the records can take time. Respect cancellation up to the
		// storage boundary and rebuild only when a request was removed.
		active := plans[:0]
		for _, plan := range plans {
			if err := plan.request.ctx.Err(); err != nil {
				finishApply(plan, err)
				continue
			}
			active = append(active, plan)
		}
		if len(active) == len(plans) {
			return active, s.commitApplyBatch(active, &batch, last, documents)
		}
		plans = active
	}
	return nil, nil
}

func packApplyPlans(batch *tarp.WriteBatch, plans []applyPlan) (*document.UpdateTime, int) {
	// Document and index records and the highest reserved update time publish
	// together. Each request keeps its assigned time.
	var last *document.UpdateTime
	documents := 0
	for _, plan := range plans {
		documents += plan.documents
		for _, record := range plan.records {
			if record.delete {
				batch.Delete(record.key)
			} else {
				batch.Put(record.key, record.value)
			}
		}
		if plan.updateTime != nil {
			last = plan.updateTime
		}
	}
	if last != nil {
		batch.Put(updateTimeKey, encodeUpdateTime(*last))
	}
	return last, documents
}

func (s *Store) commitApplyBatch(plans []applyPlan, batch *tarp.WriteBatch, last *document.UpdateTime, documents int) error {
	if s.Fenced() {
		return document.ErrUnavailable
	}
	started := s.observationStart()
	err := s.apply(batch)
	outcome := tarp.Committed
	if err != nil {
		outcome = tarp.NotApplied
		// Use this call's outcome. ErrUnhealthy can wrap an older failure.
		if op, ok := err.(*tarp.OpError); ok {
			outcome = op.Outcome
		}
	}
	if outcome == tarp.Unknown || errors.Is(err, tarp.ErrUnhealthy) {
		s.fence()
	}
	if s.observer != nil {
		metadata := 0
		if last != nil {
			metadata = 1
		}
		s.observer.ObserveCommit(time.Since(started), outcome, len(plans))
		s.observer.ObserveApplyRecords(documents, batch.Len()-documents-metadata, metadata)
		if err != nil {
			s.observer.ObserveStorageWriteError(err)
		}
	}
	switch outcome {
	case tarp.Committed:
		if last != nil {
			s.lastUpdateTime = *last
		}
		for _, plan := range plans {
			if plan.pendingIndexError != nil {
				s.pendingIndex.err = plan.pendingIndexError
			}
		}
		return nil
	case tarp.Unknown:
		return document.ErrUnknownCommit
	default:
		return s.storageError(err)
	}
}

func (s *Store) prepareApply(ctx context.Context, operations []document.Operation, last document.UpdateTime) (applyPlan, error) {
	var plan applyPlan
	var readTime, indexTime, encodeTime time.Duration
	if s.observer != nil {
		defer func() {
			s.observer.ObserveStoragePhase("Apply", "previous_document_read", readTime)
			s.observer.ObserveStoragePhase("Apply", "index_changes", indexTime)
			s.observer.ObserveStoragePhase("Apply", "record_encode", encodeTime)
		}()
	}
	for _, op := range operations {
		key := storageKey(op.Key)
		started := s.observationStart()
		current, err := s.readDocument(ctx, op.Key, key)
		accumulateElapsed(started, &readTime)
		exists := err == nil
		if err != nil && !errors.Is(err, document.ErrNotFound) {
			return applyPlan{}, err
		}
		var createTime, currentUpdateTime document.UpdateTime
		if exists {
			createTime = document.UpdateTime(current.GetCreateTime().AsTime().UnixMicro())
			currentUpdateTime = document.UpdateTime(current.GetUpdateTime().AsTime().UnixMicro())
		}
		if err := op.Check(currentUpdateTime, exists); err != nil {
			return applyPlan{}, err
		}
		if op.Kind == document.Check || op.Kind == document.Delete && !exists {
			continue
		}
		var previous *flashlightv1.MapValue
		if exists {
			previous = &flashlightv1.MapValue{Fields: current.GetFields()}
		}
		newBody := op.Body
		if op.Kind == document.Delete {
			newBody = nil
		} else if op.UpdateMask != nil {
			newBody, err = mergeDocumentBody(op, previous)
			if err != nil {
				return applyPlan{}, err
			}
		}
		started = s.observationStart()
		err = s.addIndexChanges(ctx, &plan.records, op.Key, previous, newBody, &plan.pendingIndexError)
		accumulateElapsed(started, &indexTime)
		if err != nil {
			return applyPlan{}, err
		}

		plan.documents++
		if op.Kind == document.Delete {
			plan.records.Delete(key)
			continue
		}
		if plan.updateTime == nil {
			updateTime, err := s.nextUpdateTime(last)
			if err != nil {
				return applyPlan{}, err
			}
			plan.updateTime = &updateTime
		}
		if !exists {
			createTime = *plan.updateTime
		}
		started = s.observationStart()
		record, err := encode(op.Key, createTime, *plan.updateTime, newBody)
		accumulateElapsed(started, &encodeTime)
		if err != nil {
			return applyPlan{}, err
		}
		plan.records.Put(key, record)
	}
	return plan, ctx.Err()
}
