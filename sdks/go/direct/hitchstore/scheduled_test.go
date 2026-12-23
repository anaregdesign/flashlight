package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type registeredSpace struct {
	*feedSpace
	name string
}

func (s registeredSpace) Name() string { return "flashlight." + s.name }

// The fake clock allows every idle stream to reach its deadline. The last
// target receives real fixture events after the first full rotation. Pause
// the resulting guarded Apply so all four active charges can be observed.
func TestNamespacePoolBounds(t *testing.T) {
	for _, count := range []int{1, 10} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limits := workerpool.DefaultLimits()
				limits.Workers, limits.Streams, limits.Controls, limits.Queue = 1, 1, 1, 1
				limits.Bytes = 21 << 20
				pool, err := workerpool.New(limits)
				if err != nil {
					t.Fatal(err)
				}
				feeds := make([]*feedSpace, count)
				resume := make(chan struct{})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				for i := range count {
					f, s, sub := feedFixture(t)
					feeds[i] = f
					name := fmt.Sprintf("ns%d", i)
					space := registeredSpace{f, name}
					s.space = hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
						select {
						case <-ctx.Done():
							return nil, ctx.Err()
						case <-resume:
						}
						if req.Keyspace != space.Name() {
							return nil, errors.New("projection escaped its binding")
						}
						// The backing in-memory fixture accepts only its local test name.
						req.Keyspace = f.Space.Name()
						return f.Space.Apply(ctx, req)
					}}
					f.receive = func() (*hitch.Delivery, error) {
						if i == count-1 && f.opens == 2 {
							return f.page, nil
						}
						<-f.ctx.Done()
						return nil, f.ctx.Err()
					}
					task, err := s.ProjectionTask(ctx, name, sub, "")
					if err != nil {
						t.Fatal(err)
					}
					if err := pool.Register(task); err != nil {
						t.Fatal(err)
					}
				}
				done := make(chan error, 1)
				go func() { done <- pool.Run(ctx) }()
				<-pool.Started()
				synctest.Wait()
				idle := pool.Stats()
				var stacks bytes.Buffer
				if err := pprof.Lookup("goroutine").WriteTo(&stacks, 2); err != nil {
					t.Fatal(err)
				}
				readers := strings.Count(stacks.String(), "hitchstore.(*projectionStep).receive(")
				if idle.Used.Workers != 0 || idle.Used.Streams != 1 || idle.Used.Controls != 1 || idle.Queued > 1 || idle.Registered != count || readers != 1 {
					t.Fatalf("idle %+v readers=%d", idle, readers)
				}
				time.Sleep(time.Duration(count+1) * time.Second)
				synctest.Wait()
				busy := pool.Stats()
				if busy.Used.Workers != 1 || busy.Used.Streams != 1 || busy.Used.Controls != 1 || busy.Used.Bytes != 20<<20+256<<10 || busy.Queued > 1 {
					t.Fatalf("busy %+v", busy)
				}
				for i, f := range feeds {
					if f.opens == 0 || f.acks != 0 || f.opens != f.closes {
						t.Fatalf("target %d: %+v", i, f)
					}
				}
				close(resume)
				synctest.Wait()
				if feeds[count-1].acks != 1 {
					t.Fatal("last target did not ACK")
				}
				cancel()
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				for i, f := range feeds {
					if f.opens != f.closes {
						t.Fatalf("unjoined stream %d", i)
					}
				}
				stopped := pool.Stats()
				if stopped.Used != (workerpool.Cost{}) || stopped.Running != 0 {
					t.Fatalf("leaked charges %+v", stopped)
				}
				t.Logf("registrations=%d receive goroutines=%d idle=%+v load=%+v drained=%+v", count, readers, idle.Used, busy.Used, stopped.Used)
			})
		})
	}
}

func TestStaticProjectionEmptyBackoffBoundsReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		f.receive = func() (*hitch.Delivery, error) {
			<-f.ctx.Done()
			return nil, f.ctx.Err()
		}
		limits := workerpool.DefaultLimits()
		limits.Workers, limits.Streams, limits.Controls, limits.Queue = 1, 1, 1, 1
		pool, err := workerpool.New(limits)
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.ProjectionTask(t.Context(), "test", sub, "")
		if err != nil {
			t.Fatal(err)
		}
		if task.Cost != (workerpool.Cost{Controls: 1, Streams: 1, Bytes: 20<<20 + 256<<10}) {
			t.Fatalf("static projection cost %+v", task.Cost)
		}
		if err := pool.Register(task); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		synctest.Wait()
		time.Sleep(30001 * time.Millisecond)
		synctest.Wait()
		if len(f.openTimes) > 32 || f.inspects > 32 || len(f.emptyTimes) != len(f.openTimes) {
			t.Fatalf("idle read budget exceeded: Inspects=%d StreamOpens=%d Empty=%d", f.inspects, len(f.openTimes), len(f.emptyTimes))
		}
		for i, empty := range f.emptyTimes {
			if i+1 < len(f.openTimes) && f.openTimes[i+1].Sub(empty) > 500*time.Millisecond {
				t.Fatalf("read %d resumed after %v", i, f.openTimes[i+1].Sub(empty))
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if stats := pool.Stats(); stats.Used != (workerpool.Cost{}) || stats.Running != 0 {
			t.Fatalf("idle projection leaked reservations: %+v", stats)
		}
	})
}

func TestStaticProjectionAdmissionYieldsControlToPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		cfg := governor.DefaultConfig()
		cfg.Concurrency, cfg.MinInterval = 1, time.Second
		g, err := governor.New(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		g.Release(false)
		s.ConfigureProjection(g, nil)
		pending, peerRan := make(chan struct{}), make(chan struct{})
		var pendingOnce sync.Once
		task, err := s.ProjectionTask(t.Context(), "test", sub, "")
		if err != nil {
			t.Fatal(err)
		}
		poolLimits := workerpool.DefaultLimits()
		poolLimits.Workers, poolLimits.Controls, poolLimits.Streams = 1, 1, 1
		pool, err := workerpool.New(poolLimits)
		if err != nil {
			t.Fatal(err)
		}
		step := task.Step
		task.Step = func(ctx context.Context) workerpool.Result {
			result := step(ctx)
			if !result.Next.IsZero() {
				pendingOnce.Do(func() {
					close(pending)
					_ = pool.Wake("peer")
				})
			}
			return result
		}
		if err := pool.Register(task); err != nil {
			t.Fatal(err)
		}
		if err := pool.Register(workerpool.Task{ID: "peer", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			select {
			case <-pending:
			default:
				return workerpool.Result{Next: time.Now().Add(time.Hour)}
			}
			return workerpool.WithWorker(ctx, func(context.Context) workerpool.Result {
				close(peerRan)
				return workerpool.Result{}
			})
		}}); err != nil {
			t.Fatal(err)
		}
		g.SetAdmissionWake(func() { _ = pool.Wake(task.ID) })
		ctx, cancel := context.WithCancel(t.Context())
		f.onAck = cancel
		start := time.Now()
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		select {
		case <-peerRan:
			if elapsed := time.Since(start); elapsed >= cfg.MinInterval {
				t.Fatalf("peer ran after the admission interval: %v", elapsed)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("peer could not use the single Worker and Control while projection admission waited")
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if f.acks != 1 || f.opens != 1 || f.opens != f.closes {
			t.Fatalf("deferred wave was not completed on one joined stream: %+v", f)
		}
	})
}

func TestManagedProjectionAdmissionYieldsControlToPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		cfg := governor.DefaultConfig()
		cfg.Concurrency, cfg.MinInterval = 1, time.Second
		g, err := governor.New(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.Acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		g.Release(false)
		s.ConfigureProjection(g, nil)
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		step := projectionStep{store: s, sub: sub}
		h, owned, err := step.inspect(ctx)
		if err != nil || !owned {
			t.Fatal(owned, err)
		}
		var joined sync.WaitGroup
		joined.Add(1)
		job := projectionJob{ctx: ctx, cancel: cancel, joined: &joined, step: step, sub: h, frame: &hitch.MemberDelivery{Delivery: f.page}, admission: g.NewAdmission()}
		p := &ManagedProjection{steps: []projectionStep{step}, jobs: []projectionJob{job}}
		pending, peerRan := make(chan struct{}), make(chan struct{})
		poolLimits := workerpool.DefaultLimits()
		poolLimits.Workers, poolLimits.Controls = 1, 1
		pool, err := workerpool.New(poolLimits)
		if err != nil {
			t.Fatal(err)
		}
		tasks := p.Tasks(pool)
		if len(tasks) != 5 || tasks[0].Cost != (workerpool.Cost{Receivers: 1, Bytes: 2 << 20}) {
			t.Fatalf("managed receiver costs %+v", tasks)
		}
		for _, task := range tasks[1:] {
			if task.Cost != (workerpool.Cost{Controls: 1, Bytes: 20 << 20}) {
				t.Fatalf("managed lane cost %+v", task.Cost)
			}
		}
		lane := tasks[1]
		apply := lane.Step
		lane.Step = func(ctx context.Context) workerpool.Result {
			result := apply(ctx)
			if !result.Next.IsZero() {
				close(pending)
				_ = pool.Wake("peer")
			}
			return result
		}
		if err := pool.Register(lane); err != nil {
			t.Fatal(err)
		}
		if err := pool.Register(workerpool.Task{ID: "peer", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			select {
			case <-pending:
			default:
				return workerpool.Result{Next: time.Now().Add(time.Hour)}
			}
			return workerpool.WithWorker(ctx, func(context.Context) workerpool.Result {
				close(peerRan)
				return workerpool.Result{}
			})
		}}); err != nil {
			t.Fatal(err)
		}
		g.SetAdmissionWake(func() { _ = pool.Wake(lane.ID) })
		start := time.Now()
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		select {
		case <-peerRan:
			if elapsed := time.Since(start); elapsed >= cfg.MinInterval {
				t.Fatalf("managed peer ran after the admission interval: %v", elapsed)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("managed peer could not use the single Worker and Control while admission waited")
		}
		cancel(nil)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		p.jobMu.Lock()
		p.jobs = nil
		p.jobMu.Unlock()
		job.finish()
		joined.Wait()
	})
}

func TestManagedFence(t *testing.T) {
	for _, change := range []string{"generation", "epoch", "routing", "consumer", "principal", "history", "policy", "cancel", "unknown"} {
		t.Run(change, func(t *testing.T) {
			f, s, sub := feedFixture(t)
			f.state, _ = f.Inspect(t.Context(), hitch.Subscription{})
			f.state.Policy.Principals = []string{"projector"}
			f.state.Assignment = &hitch.ClusterAssignment{Principal: "projector", Consumer: "other"}
			f.state.Generation = 1
			task, err := s.ProjectionTask(t.Context(), "test", sub, "projector")
			if err != nil {
				t.Fatal(err)
			}
			if r := task.Step(t.Context()); r.Err != nil || r.Next.IsZero() || f.opens != 0 {
				t.Fatalf("unassigned target read: %+v", r)
			}
			f.state.Assignment.Consumer = sub.Consumer
			p := projectionStep{store: s, sub: sub, principal: "projector"}
			h, owned, err := p.inspect(t.Context())
			if err != nil || !owned {
				t.Fatal(owned, err)
			}
			wave, err := p.receive(t.Context(), h)
			if err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			switch change {
			case "generation":
				f.state.Generation++
			case "epoch":
				f.state.Epoch++
			case "routing":
				f.state.RoutingRevision++
			case "consumer":
				f.state.Assignment.Consumer = "other"
			case "principal":
				f.state.Assignment.Principal = "other"
			case "history":
				f.state.Incarnation = []byte("new")
			case "policy":
				f.state.Policy.Protected = false
			case "cancel":
				stop()
			case "unknown":
				f.unknownAt = f.applied + 1
			}
			err = p.complete(ctx, h, wave)
			if err == nil || f.acks != 0 {
				t.Fatal("obsolete assignment advanced", err)
			}
			if change == "unknown" && !errors.Is(p.fail(ctx, err).Err, document.ErrUnknownCommit) {
				t.Fatal("lost unknown", err)
			}
		})
	}
}

func TestNamespaceAckOracle(t *testing.T) {
	data, err := os.ReadFile("testdata/namespace_ack.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 24 {
		t.Fatal(len(lines))
	}
	for _, line := range lines {
		var n int
		var owner, finished, uncertain, want bool
		if _, err := fmt.Sscan(line, &n, &owner, &finished, &uncertain, &want); err != nil {
			t.Fatal(err)
		}
		var completion error
		if !finished {
			completion = document.ErrConflict
		}
		if uncertain {
			completion = document.ErrUnknownCommit
		}
		if got := canAck(n, owner, completion); got != want {
			t.Fatal(line, got)
		}
	}
}

func TestScaleIsolation(t *testing.T) {
	pool, err := workerpool.New(workerpool.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	p := &ManagedProjection{}
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	entered := make(chan struct{})
	release := make(chan struct{})
	confirmed := make(chan struct{})
	var joined sync.WaitGroup
	for i := range 2 {
		f, s, sub := feedFixture(t)
		f.state, _ = f.Inspect(ctx, hitch.Subscription{})
		f.state.Policy.Principals = []string{"projector"}
		f.state.Assignment = &hitch.ClusterAssignment{Principal: "projector", Consumer: sub.Consumer}
		f.state.Generation = 1
		step := projectionStep{store: s, sub: sub, principal: "projector"}
		h, owned, err := step.inspect(ctx)
		if !owned || err != nil {
			t.Fatal(owned, err)
		}
		if i == 0 {
			s.space = hookedSpace{Keyspace: f, apply: func(ctx context.Context, q *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
				close(entered)
				select {
				case <-release:
					return f.Apply(ctx, q)
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}}
		} else {
			f.onAck = func() { <-entered; close(confirmed) }
		}
		joined.Add(1)
		p.steps = append(p.steps, step)
		p.jobs = append(p.jobs, projectionJob{ctx: ctx, cancel: cancel, joined: &joined, step: step, sub: h, frame: &hitch.MemberDelivery{Delivery: f.page}, admission: s.gate.NewAdmission()})
	}
	for _, task := range p.Tasks(pool)[1:] {
		if err := pool.Register(task); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- pool.Run(ctx) }()
	select {
	case <-confirmed:
		close(release)
	case <-time.After(5 * time.Second):
		t.Fatal("unrelated projection blocked")
	case err := <-done:
		t.Fatalf("pool stopped: %v (%v)", err, context.Cause(ctx))
	}
	joined.Wait()
	cancel(nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
