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
)

const samplePeriod = 5 * time.Second

func (m *Metrics) Wait() { m.publisher.Wait() }

// PublishApplyLatency is optional and must be called once before serving.
// The publisher owns a dedicated path in a trusted local directory. It logs
// write failures and leaves the previous sample to expire in the reader.
func (m *Metrics) PublishApplyLatency(ctx context.Context, path string) error {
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
	m.publisher.Go(func() { m.applyLatency.publish(ctx, path) })
	return nil
}

// Retain only the latest 1024 completed handler calls in each window. Copy
// under the lock and keep sorting, encoding and I/O off the request path.
type applyWindow struct {
	mu          sync.Mutex
	values      [1024]time.Duration
	next, count int
}

func (w *applyWindow) record(d time.Duration) {
	w.mu.Lock()
	w.values[w.next] = d
	w.next = (w.next + 1) % len(w.values)
	w.count = min(w.count+1, len(w.values))
	w.mu.Unlock()
}

type latencySample struct {
	UnixMS int64 `json:"unix_ms"`
	P95US  int64 `json:"p95_us"`
}

func (s latencySample) encode() []byte {
	return fmt.Appendf(nil, "{\"unix_ms\":%d,\"p95_us\":%d}\n", s.UnixMS, s.P95US)
}

func (w *applyWindow) capture() (latencySample, bool) {
	w.mu.Lock()
	// A delayed ticker value could precede some observations in this window.
	end := time.Now()
	values := slices.Clone(w.values[:w.count])
	w.next, w.count = 0, 0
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

func (w *applyWindow) publish(ctx context.Context, path string) {
	ticker := time.NewTicker(samplePeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if sample, ok := w.capture(); ok && ctx.Err() == nil {
				if err := sample.write(path); err != nil {
					slog.Warn("Apply latency publication failed", "error", err)
				}
			}
		}
	}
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
