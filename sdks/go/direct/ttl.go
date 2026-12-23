package direct

import (
	"context"
	"log/slog"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
)

const ttlPassBytes = 17 << 20

type ttlWorker struct {
	collectors []*hitchstore.Collector
	next       time.Time
	index      int
}

func ttlTask(collectors []*hitchstore.Collector) workerpool.Task {
	w := &ttlWorker{collectors: collectors}
	return workerpool.Task{
		ID:   "flashlight/ttl",
		Path: []string{"flashlight", "ttl"},
		// 32 maximum-sized Hitch records plus keys and transport framing.
		Cost: workerpool.Cost{Workers: 1, Bytes: ttlPassBytes},
		Step: w.run,
	}
}

func (w *ttlWorker) run(ctx context.Context) workerpool.Result {
	if err := ctx.Err(); err != nil {
		return workerpool.Result{}
	}
	now := time.Now()
	if w.next.IsZero() {
		w.next = now.Add(time.Second)
		return workerpool.Result{Next: w.next}
	}
	if now.Before(w.next) {
		return workerpool.Result{Next: w.next}
	}

	pass, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := w.collectors[w.index].Pass(pass, 32)
	cancel()
	w.index = (w.index + 1) % len(w.collectors)
	w.next = time.Now().Add(time.Second)
	if err != nil && ctx.Err() == nil {
		slog.Warn("Document TTL pass interrupted", "error", err)
	}
	return workerpool.Result{Next: w.next}
}
