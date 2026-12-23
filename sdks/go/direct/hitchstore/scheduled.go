package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	sdk "github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// A registration holds metadata only. The same pool controls all streams,
// inspections and active reconciliations for all Namespaces in the replica.
type projectionStep struct {
	store        *Store
	sub          document.Subscription
	principal    string
	incarnation  string
	admission    *governor.Admission
	pending      *projectionWave
	pendingSub   hitch.Subscription
	progress     *projectionProgress
	backoff      time.Duration
	emptyBackoff time.Duration
}

// ProjectionTask validates a single partition before registering it. A nonempty
// principal selects managed assignment. Only the pool may invoke the Step.
func (s *Store) ProjectionTask(ctx context.Context, namespace string, sub document.Subscription, principal string) (workerpool.Task, error) {
	key, err := sdk.NamespaceKeyspace(namespace)
	_, n := s.ProjectionFeed()
	if err != nil || s.space.Name() != key || sub.Group != document.ProjectionGroup || sub.Partition >= n || sub.Generation != 0 || sub.ClusterIncarnation != "" {
		return workerpool.Task{}, document.ErrInvalidArgument
	}
	p := &projectionStep{store: s, sub: sub, principal: principal, backoff: time.Second, emptyBackoff: 100 * time.Millisecond, admission: s.gate.NewAdmission()}
	if _, _, err := p.inspect(ctx); err != nil {
		return workerpool.Task{}, err
	}
	partition := strconv.FormatUint(uint64(sub.Partition), 10)
	return workerpool.Task{
		ID: key + "/" + partition, Path: []string{namespace, "flashlight", partition},
		Cost: workerpool.Cost{Streams: 1, Controls: 1, Bytes: int64((4+s.gate.BatchKeys())<<20) + projectionBytes},
		Step: p.run,
	}, nil
}

func (p *projectionStep) inspect(ctx context.Context) (hitch.Subscription, bool, error) {
	s := p.store
	m, h, err := s.subscription(p.sub)
	if err != nil {
		return h, false, err
	}
	h.ClusterIncarnation = []byte(p.incarnation)
	start := time.Now()
	state, err := m.Inspect(ctx, h)
	s.telemetry.Scan(start, err)
	if err != nil {
		return h, false, projectionError(err)
	}
	return p.observe(h, state)
}
func (p *projectionStep) observe(h hitch.Subscription, state *hitch.ClusterInspectResponse) (hitch.Subscription, bool, error) {
	s := p.store
	if !state.GetExists() || state.Partitions != s.feed.Partitions || state.RoutingRevision != s.feed.Revision() || len(state.Incarnation) == 0 || p.incarnation != "" && p.incarnation != string(state.Incarnation) {
		return h, false, document.ErrChangeFeedNotReady
	}
	if err := validateProjection(state); err != nil {
		return h, false, err
	}
	p.incarnation = string(state.Incarnation)
	h.ClusterIncarnation, h.Generation = state.Incarnation, state.Generation
	h.ExpectedAssignmentEpoch = &state.Epoch
	a := state.Assignment
	owned := true
	if p.principal != "" {
		if !slices.Contains(state.Policy.Principals, p.principal) {
			return h, false, document.ErrChangeFeedNotReady
		}
		owned = a.GetConsumer() == h.Consumer && a.GetPrincipal() == p.principal
		if owned && h.Generation == 0 {
			return h, false, document.ErrChangeFeedNotReady
		}
	} else if a != nil {
		return h, false, document.ErrChangeFeedNotReady
	}
	s.telemetry.InspectAt(h.Partition, state, time.Now())
	s.telemetry.Owned(h.Partition, owned)
	return h, owned, nil
}

// Holding a stream does not reserve a worker. End an idle read so an uncovered
// partition can obtain the next lease. Keep no stream between Steps.
func (p *projectionStep) receive(ctx context.Context, h hitch.Subscription) (projectionWave, error) {
	var wave projectionWave
	s := p.store
	read, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	defer stop()
	h.MaxInFlight = 1
	stream, err := s.messages.subscribe(read, h, nil, uint32(s.projectionCredit()), projectionBytes)
	if err != nil {
		return wave, projectionDeliveryError(err)
	}
	defer func() { stop(); stream.Close() }()
	for read.Err() == nil {
		d, err := stream.Receive()
		if err != nil {
			if read.Err() == context.DeadlineExceeded && ctx.Err() == nil && classify(projectionDeliveryError(err)) < terminal {
				return wave, nil
			}
			return wave, projectionDeliveryError(err)
		}
		delivery, err := s.decodeDelivery(p.sub, d, false, true)
		if err != nil {
			return wave, err
		}
		if len(delivery.Changes) == 0 {
			continue
		}
		wave.epoch = d.AssignmentEpoch
		err = wave.add(projectionFrame{Delivery: delivery, size: d.OutstandingBytes}, 0)
		return wave, err
	}
	return wave, ctx.Err()
}

func (p *projectionStep) run(ctx context.Context) workerpool.Result {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var h hitch.Subscription
	var wave projectionWave
	if p.pending != nil {
		wave, h = *p.pending, p.pendingSub
		current, owned, err := p.inspect(ctx)
		if err != nil {
			return p.fail(ctx, err)
		}
		if !owned {
			p.pending = nil
			p.progress = nil
			p.cancelAdmission()
			return p.idle()
		}
		if current.Generation != h.Generation || current.ExpectedAssignmentEpoch == nil || *current.ExpectedAssignmentEpoch != wave.epoch {
			p.pending = nil
			p.progress = nil
			p.cancelAdmission()
			return workerpool.Result{More: true}
		}
		h = current
	} else {
		var owned bool
		var err error
		h, owned, err = p.inspect(ctx)
		if err != nil {
			return p.fail(ctx, err)
		}
		if !owned {
			p.cancelAdmission()
			return p.idle()
		}
		wave, err = p.receive(ctx, h)
		if err != nil {
			return p.fail(ctx, err)
		}
	}
	if len(wave.tokens) == 0 {
		p.cancelAdmission()
		return p.idle()
	}
	p.emptyBackoff = 100 * time.Millisecond
	if err := p.completeHostedWithAdmission(ctx, h, wave, p.admission); err != nil {
		var pending admissionPending
		if errors.As(err, &pending) {
			p.pending = &wave
			p.pendingSub = h
			return workerpool.Result{Next: pending.next}
		}
		return p.fail(ctx, err)
	}
	p.pending = nil
	p.backoff = time.Second
	return workerpool.Result{More: true}
}

func (p *projectionStep) idle() workerpool.Result {
	delay := p.emptyBackoff
	if delay <= 0 {
		delay = 100 * time.Millisecond
	}
	p.emptyBackoff = min(delay*2, 500*time.Millisecond)
	return workerpool.Result{Next: time.Now().Add(delay)}
}

func (p *projectionStep) complete(ctx context.Context, h hitch.Subscription, wave projectionWave) error {
	return p.completeWithWorker(ctx, h, wave, false, nil)
}

func (p *projectionStep) completeHosted(ctx context.Context, h hitch.Subscription, wave projectionWave) error {
	return p.completeHostedWithAdmission(ctx, h, wave, nil)
}

func (p *projectionStep) completeHostedWithAdmission(ctx context.Context, h hitch.Subscription, wave projectionWave, admission *governor.Admission) error {
	return p.completeWithWorker(ctx, h, wave, true, admission)
}

func (p *projectionStep) completeWithWorker(ctx context.Context, h hitch.Subscription, wave projectionWave, useWorker bool, admission *governor.Admission) error {
	s := p.store
	// Reconcile distinct keys in serial batches under the one borrowed worker.
	// A cancelled or failed batch invalidates the entire prefix.
	var err error
	if useWorker && admission != nil {
		err = s.projectKeysWithProgress(ctx, wave.keys, admission, &p.progress)
	} else {
		err = s.projectKeysWithAdmission(ctx, wave.keys, useWorker, admission)
	}
	if err != nil {
		return err
	}
	latest, owned, err := p.inspect(ctx)
	if err != nil {
		return err
	}
	if !canAck(wave.events, owned && latest.Generation == h.Generation && latest.ExpectedAssignmentEpoch != nil && *latest.ExpectedAssignmentEpoch == wave.epoch, ctx.Err()) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return document.ErrConflict
	}
	next, err := s.messages.AckCompleted(ctx, h, wave.tokens)
	if err != nil {
		return projectionDeliveryError(err)
	}
	if next != wave.end {
		return errors.New("unexpected projection acknowledgment offset")
	}
	s.telemetry.Ack(h.Partition, wave.events)
	return nil
}

func (p *projectionStep) fail(ctx context.Context, err error) workerpool.Result {
	p.pending = nil
	p.progress = nil
	p.cancelAdmission()
	decision := classify(err)
	if decision < terminal && ctx.Err() == context.Canceled {
		return workerpool.Result{}
	}
	if decision == retry {
		p.store.telemetry.Retry()
		delay := jitter(p.backoff)
		p.backoff = min(10*time.Second, p.backoff*2)
		return workerpool.Result{More: true, RetryAt: time.Now().Add(delay)}
	}
	return workerpool.Result{Err: fmt.Errorf("projection %s partition %d: %w", p.store.space.Name(), p.sub.Partition, err)}
}

func (p *projectionStep) cancelAdmission() {
	if p.admission != nil {
		p.admission.Cancel()
	}
}

// A nil completion means every reconciled key is confirmed, including
// the cancellation check. Treat uncertain completion as a hard stop.
func canAck(events int, current bool, completion error) bool {
	return events > 0 && current && completion == nil
}
