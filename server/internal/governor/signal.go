package governor

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"time"
)

type sample struct {
	unixMS int64
	p95US  uint64
}

func (s sample) status(budget time.Duration, nowMS int64) string {
	switch {
	case budget == 0:
		return "disabled"
	case s.unixMS <= 0 || s.unixMS > nowMS || s.p95US == 0:
		return "invalid"
	case nowMS-s.unixMS > 30000:
		return "stale"
	case s.p95US > uint64(budget.Microseconds()):
		return "high"
	default:
		return "healthy"
	}
}

func (g *Gate) monitor(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s := readSample(g.config.ApplyLatencyFile)
		g.mu.Lock()
		// Never preserve a prior healthy sample after a failed poll.
		g.sample = s
		g.wake()
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// A trusted publisher atomically replaces the file in a controlled directory.
// Check the file type before opening (e.g. a FIFO) and again on the opened file.
func readSample(path string) sample {
	const maxBytes = 256
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return sample{}
	}
	f, err := os.Open(path)
	if err != nil {
		return sample{}
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return sample{}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) != info.Size() {
		return sample{}
	}
	s := decodeSample(data)
	if s.unixMS > time.Now().UnixMilli() {
		return sample{}
	}
	return s
}

// Require exactly one occurrence of each field. Decoding directly into a
// struct would silently allow duplicate and case-insensitive JSON keys.
func decodeSample(data []byte) sample {
	if !json.Valid(data) {
		return sample{}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return sample{}
	}
	var s sample
	for range 2 {
		field, err := d.Token()
		if err != nil {
			return sample{}
		}
		switch field {
		case "unix_ms":
			if d.Decode(&s.unixMS) != nil || s.unixMS <= 0 {
				return sample{}
			}
		case "p95_us":
			if d.Decode(&s.p95US) != nil || s.p95US == 0 {
				return sample{}
			}
		default:
			return sample{}
		}
	}
	if d.More() || s.unixMS == 0 || s.p95US == 0 {
		return sample{}
	}
	return s
}
