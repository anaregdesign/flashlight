package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
)

const samplePeriod = 5 * time.Second

// ConfigureApplyLatency validates the optional output before serving.
// Publication itself is registered as a bounded workerpool Task.
func (m *Metrics) ConfigureApplyLatency(path string) error {
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) || m.applyLatency != nil {
		return errors.New("Apply latency output requires one absolute file path")
	}
	if err := checkOutput(path); err != nil {
		return fmt.Errorf("check Apply latency output: %w", err)
	}
	m.applyLatency = new(applyWindow)
	m.applyLatencyPath = path
	return nil
}

func (m *Metrics) ApplyLatencyTask(wake func()) (workerpool.Task, bool) {
	w := m.applyLatency
	if w == nil {
		return workerpool.Task{}, false
	}
	path := m.applyLatencyPath
	w.mu.Lock()
	w.wake = wake
	w.mu.Unlock()
	return workerpool.Task{
		ID:   "flashlight/apply-latency",
		Path: []string{"flashlight", "control"},
		Cost: workerpool.Cost{Controls: 1, Bytes: 1 << 20},
		Step: func(ctx context.Context) workerpool.Result {
			if err := ctx.Err(); err != nil {
				return workerpool.Result{}
			}
			due, active := w.deadline()
			if !active {
				return workerpool.Result{}
			}
			if now := time.Now(); now.Before(due) {
				return workerpool.Result{Next: due}
			}
			sample, ok := w.capture()
			if !ok {
				return workerpool.Result{}
			}
			if ctx.Err() == nil {
				if err := sample.write(path); err != nil {
					slog.Warn("Apply latency publication failed", "error", err)
				} else {
					w.publish(sample)
				}
			}
			if due, active := w.deadline(); active {
				return workerpool.Result{Next: due}
			}
			return workerpool.Result{}
		},
	}, true
}

// Retain only the latest 1024 completed handler calls in each window. Copy
// under the lock and keep sorting, encoding and I/O off the request path.
type applyWindow struct {
	mu          sync.Mutex
	values      [1024]time.Duration
	next, count int
	started     time.Time
	wake        func()
	published   governor.Sample
}

func (w *applyWindow) publish(s latencySample) {
	w.mu.Lock()
	w.published = governor.Sample{UnixMS: s.UnixMS, P95US: uint64(s.P95US)}
	w.mu.Unlock()
}

func (w *applyWindow) servingSample() governor.Sample {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.published
}

func (w *applyWindow) record(d time.Duration) {
	w.mu.Lock()
	first := w.count == 0
	if first {
		w.started = time.Now()
	}
	w.values[w.next] = d
	w.next = (w.next + 1) % len(w.values)
	w.count = min(w.count+1, len(w.values))
	wake := w.wake
	w.mu.Unlock()
	if first && wake != nil {
		wake()
	}
}

type latencySample struct {
	UnixMS int64 `json:"unix_ms"`
	P95US  int64 `json:"p95_us"`
}

func (s latencySample) encode() []byte {
	return fmt.Appendf(nil, "{\"unix_ms\":%d,\"p95_us\":%d}\n", s.UnixMS, s.P95US)
}

func (w *applyWindow) deadline() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.count == 0 {
		return time.Time{}, false
	}
	return w.started.Add(samplePeriod), true
}

func (w *applyWindow) capture() (latencySample, bool) {
	w.mu.Lock()
	end := time.Now()
	if w.count == 0 || end.Before(w.started.Add(samplePeriod)) {
		w.mu.Unlock()
		return latencySample{}, false
	}
	values := slices.Clone(w.values[:w.count])
	w.next, w.count = 0, 0
	w.started = time.Time{}
	w.mu.Unlock()
	if len(values) == 0 {
		return latencySample{}, false
	}
	slices.Sort(values)
	rank := (95*len(values) + 99) / 100
	// Round up, including a minimum positive value for sub-clock resolution.
	us := 1 + (max(values[rank-1], 1) - 1).Microseconds()
	return latencySample{UnixMS: end.UnixMilli(), P95US: us}, true
}

// Permit process restarts with a prior, private sample. Never replace a
// symlink, special file or unrelated contents supplied as an output path.
func checkOutput(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("existing Apply latency output must be a private regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return err
	}
	var s latencySample
	if json.Unmarshal(data, &s) != nil || s.UnixMS <= 0 || s.P95US <= 0 || !bytes.Equal(data, s.encode()) {
		return errors.New("refusing to replace an unrecognized Apply latency output")
	}
	return nil
}

func (s latencySample) write(path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".apply-latency-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(s.encode())
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := checkOutput(path); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
