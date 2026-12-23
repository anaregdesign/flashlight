package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// ManagedProjection uses a single watch and one current set across all
// Keyspaces. Only the set owns a Receiver. Pending work retains frame credit
// until the ordinary Camp task returns, including on cancellation.
type ManagedProjection struct {
	client *hitch.Client
	scopes []hitch.AssignmentPosition
	steps  []projectionStep
	jobMu  sync.Mutex
	jobs   []projectionJob
}

type projectionJob struct {
	ctx       context.Context
	cancel    context.CancelCauseFunc
	joined    *sync.WaitGroup
	step      projectionStep
	sub       hitch.Subscription
	frame     *hitch.MemberDelivery
	admission *governor.Admission
}

const activeFrames = 8

// OpenManagedProjection checks complete coverage before host admission.
// Group grants are observed with data credentials, never admin credentials.
func OpenManagedProjection(ctx context.Context, client *hitch.Client, stores []*Store, sub document.Subscription, principal string) (*ManagedProjection, error) {
	if client == nil || len(stores) == 0 || !document.ValidMessagingName(sub.Consumer) || sub.Group != document.ProjectionGroup || principal == "" || sub.Partition != 0 || sub.Generation != 0 || sub.ClusterIncarnation != "" {
		return nil, document.ErrInvalidArgument
	}
	p := &ManagedProjection{client: client}
	seen := map[string]bool{}
	var pin []byte
	for _, s := range stores {
		topic, n := s.ProjectionFeed()
		if topic == "" || seen[s.space.Name()] || int(n) > document.MaxProjectionPartitions-len(p.steps) {
			return nil, document.ErrInvalidArgument
		}
		seen[s.space.Name()] = true
		for i := range n {
			sub.Partition = i
			_, h, err := s.subscription(sub)
			if err != nil {
				return nil, err
			}
			p.scopes = append(p.scopes, hitch.AssignmentPosition{Keyspace: s.space.Name(), Subscription: h})
			p.steps = append(p.steps, projectionStep{store: s, sub: sub, principal: principal})
		}
	}
	for first := 0; first < len(p.scopes); first += 256 {
		end := min(first+256, len(p.scopes))
		batch, err := client.InspectMany(ctx, p.scopes[first:end])
		if err != nil {
			return nil, projectionError(err)
		}
		if len(batch) != end-first {
			return nil, document.ErrChangeFeedNotReady
		}
		for j, item := range batch {
			if item.Err != nil {
				return nil, projectionError(item.Err)
			}
			if !item.Confirmed || item.State == nil {
				return nil, document.ErrChangeFeedNotReady
			}
			if pin == nil {
				pin = bytes.Clone(item.State.Incarnation)
			}
			idx := first + j
			p.steps[idx].incarnation = string(pin)
			a := &p.scopes[idx]
			a.Subscription.ClusterIncarnation = pin
			if _, _, err := p.steps[idx].observe(a.Subscription, item.State); err != nil {
				return nil, err
			}
		}
	}
	return p, nil
}

// Tasks is called once by the owning host before the pool starts.
func (p *ManagedProjection) Tasks(pool *workerpool.Pool) []workerpool.Task {
	tasks := []workerpool.Task{{ID: "flashlight/projections", Path: []string{"flashlight", "receiver"},
		Cost: workerpool.Cost{Receivers: 1, Bytes: activeFrames * projectionBytes},
		Step: func(ctx context.Context) workerpool.Result { return p.run(ctx, pool) }}}
	size := 0
	for _, step := range p.steps {
		size = max(size, step.store.gate.BatchKeys())
	}
	for i := range projectionConcurrency {
		tasks = append(tasks, workerpool.Task{ID: laneID(i), Path: []string{"flashlight", "apply"},
			Cost: workerpool.Cost{Controls: 1, Bytes: int64((4 + size) << 20)}, Step: p.apply})
	}
	return tasks
}

func laneID(i int) string { return fmt.Sprintf("flashlight/reconcile/%d", i) }

func (j projectionJob) finish() {
	j.admission.Cancel()
	j.frame.Release()
	j.joined.Done()
}

func (p *ManagedProjection) apply(ctx context.Context) workerpool.Result {
	p.jobMu.Lock()
	if len(p.jobs) == 0 {
		p.jobMu.Unlock()
		return workerpool.Result{}
	}
	j := p.jobs[0]
	if j.ctx.Err() != nil {
		p.jobs[0] = projectionJob{}
		p.jobs = p.jobs[1:]
		more := len(p.jobs) > 0
		p.jobMu.Unlock()
		j.finish()
		return workerpool.Result{More: more}
	}
	ready, next, err := j.admission.TryAcquire(ctx)
	if err != nil {
		p.jobMu.Unlock()
		return workerpool.Result{Err: err}
	}
	if !ready {
		p.jobMu.Unlock()
		if next.IsZero() {
			next = time.Now().Add(500 * time.Millisecond)
		}
		return workerpool.Result{Next: next}
	}
	p.jobs[0] = projectionJob{}
	p.jobs = p.jobs[1:]
	p.jobMu.Unlock()

	work, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	detach := context.AfterFunc(j.ctx, stop)
	defer detach()
	d := j.frame.Delivery
	wave := projectionWave{epoch: d.AssignmentEpoch}
	delivery, err := j.step.store.decodeDelivery(j.step.sub, d, false, true)
	if err == nil && len(delivery.Changes) > 0 {
		err = wave.add(projectionFrame{Delivery: delivery, size: d.OutstandingBytes}, 0)
		if err == nil && j.step.progress != nil {
			current, owned, inspectErr := j.step.inspect(work)
			if inspectErr != nil {
				err = inspectErr
			} else if !owned || current.Generation != j.sub.Generation ||
				current.ExpectedAssignmentEpoch == nil || *current.ExpectedAssignmentEpoch != wave.epoch {
				err = document.ErrConflict
			}
		}
		if err == nil {
			err = j.step.completeHostedWithAdmission(work, j.sub, wave, j.admission)
		}
	}
	var pending admissionPending
	if errors.As(err, &pending) {
		p.jobMu.Lock()
		p.jobs = append([]projectionJob{j}, p.jobs...)
		p.jobMu.Unlock()
		return workerpool.Result{Next: pending.next}
	}
	defer j.finish()
	if err != nil {
		j.cancel(err)
		if classify(err) >= terminal {
			return workerpool.Result{Err: err}
		}
	}
	p.jobMu.Lock()
	more := len(p.jobs) > 0
	p.jobMu.Unlock()
	return workerpool.Result{More: more}
}

func (p *ManagedProjection) jobCount() int {
	p.jobMu.Lock()
	defer p.jobMu.Unlock()
	return len(p.jobs)
}

// Each replacement first terminates the reader and joins all old jobs.
// A roster notification alone never authorizes an acquisition.
func (p *ManagedProjection) run(ctx context.Context, pool *workerpool.Pool) workerpool.Result {
	err := p.watch(ctx, pool)
	if err == nil || errors.Is(err, workerpool.ErrStopped) || ctx.Err() != nil && classify(err) < terminal {
		return workerpool.Result{}
	}
	if classify(err) == retry {
		p.steps[0].store.telemetry.Retry()
		return workerpool.Result{More: true, RetryAt: time.Now().Add(jitter(time.Second))}
	}
	return workerpool.Result{Err: err}
}

func (p *ManagedProjection) watch(parent context.Context, pool *workerpool.Pool) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	watch, err := p.client.WatchAssignments(ctx, p.scopes)
	if err != nil {
		return projectionDeliveryError(err)
	}
	type update struct {
		snapshot *hitch.AssignmentSnapshot
		err      error
	}
	changes := make(chan update)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		for {
			s, err := watch.Receive()
			select {
			case changes <- update{s, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); watch.Close(); <-joined }()
	var done chan error
	var stop context.CancelFunc
	drain := func() error {
		if done == nil {
			return nil
		}
		stop()
		err := <-done
		done = nil
		if classify(err) >= terminal {
			return err
		}
		return nil
	}
	defer func() { _ = drain() }()
	var previous []int
	for {
		select {
		case <-pool.Quiescing():
			return drain()
		case <-ctx.Done():
			return drain()
		case err := <-done:
			done = nil
			stop()
			return err
		case change := <-changes:
			if change.err != nil {
				return projectionDeliveryError(change.err)
			}
			if change.snapshot == nil {
				return document.ErrChangeFeedNotReady
			}
			current := change.snapshot.Assigned
			if slices.Equal(previous, current) {
				continue
			}
			if err := drain(); err != nil {
				return err
			}
			for _, idx := range previous {
				p.steps[idx].store.telemetry.Owned(p.steps[idx].sub.Partition, false)
			}
			previous = slices.Clone(current)
			if len(current) == 0 {
				continue
			}
			child, end := context.WithCancel(ctx)
			stop = end
			completed := make(chan error, 1)
			done = completed
			go func() { completed <- p.readSet(child, pool, current) }()
		}
	}
}

func (p *ManagedProjection) members(ctx context.Context, indexes []int) ([]hitch.SubscriptionMember, error) {
	members := make([]hitch.SubscriptionMember, 0, len(indexes))
	for first := 0; first < len(indexes); first += 256 {
		ids := indexes[first:min(first+256, len(indexes))]
		positions := make([]hitch.AssignmentPosition, len(ids))
		for i, id := range ids {
			if id < 0 || id >= len(p.scopes) {
				return nil, document.ErrChangeFeedNotReady
			}
			positions[i] = p.scopes[id]
		}
		results, err := p.client.InspectMany(ctx, positions)
		if err != nil {
			return nil, projectionError(err)
		}
		if len(results) != len(ids) {
			return nil, document.ErrChangeFeedNotReady
		}
		for i, r := range results {
			if r.Err != nil {
				return nil, projectionError(r.Err)
			}
			if !r.Confirmed {
				return nil, document.ErrChangeFeedNotReady
			}
			step := &p.steps[ids[i]]
			h, owned, err := step.observe(positions[i].Subscription, r.State)
			if err != nil {
				return nil, err
			}
			if !owned {
				return nil, document.ErrConflict
			}
			h.WaitForAssignment = true
			members = append(members, hitch.SubscriptionMember{Keyspace: positions[i].Keyspace, Subscription: h, MaxEvents: uint32(step.store.projectionCredit()), MaxBytes: projectionBytes})
		}
	}
	return members, nil
}

func (p *ManagedProjection) readSet(parent context.Context, pool *workerpool.Pool, ids []int) error {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	members, err := p.members(ctx, ids)
	if err != nil {
		return err
	}
	set, err := p.client.SubscribeMany(ctx, members, hitch.SubscriptionLimits{MaxEvents: activeFrames * projectionEvents, MaxBytes: activeFrames * projectionBytes, MaxInFlight: activeFrames})
	if err != nil {
		return projectionDeliveryError(err)
	}
	defer set.Close()
	var joined sync.WaitGroup
	defer func() {
		cancel(nil)
		p.jobMu.Lock()
		pending := p.jobs
		p.jobs = nil
		p.jobMu.Unlock()
		for _, job := range pending {
			job.finish()
		}
		joined.Wait()
	}()
	for {
		frame, err := set.Receive()
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			return projectionDeliveryError(err)
		}
		if frame.Err != nil {
			return projectionDeliveryError(frame.Err)
		}
		if frame.Index < 0 || frame.Index >= len(ids) || frame.Delivery == nil {
			frame.Release()
			return document.ErrChangeFeedNotReady
		}
		d := frame.Delivery
		h := members[frame.Index].Subscription
		if d.AssignmentEpoch == 0 || !bytes.Equal(d.Incarnation, h.ClusterIncarnation) {
			frame.Release()
			return document.ErrChangeFeedNotReady
		}
		if len(d.Events) == 0 {
			frame.Release()
			continue
		}
		joined.Add(1)
		step := p.steps[ids[frame.Index]]
		job := projectionJob{ctx: ctx, cancel: cancel, joined: &joined, step: step, sub: h, frame: frame, admission: step.store.gate.NewAdmission()}
		p.jobMu.Lock()
		p.jobs = append(p.jobs, job)
		p.jobMu.Unlock()
		for i := range projectionConcurrency {
			if err := pool.Wake(laneID(i)); err != nil {
				return err
			}
		}
	}
}
