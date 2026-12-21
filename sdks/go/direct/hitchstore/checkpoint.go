package hitchstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type rebuildScope struct {
	Format      int
	Keyspace    string
	Manifest    [sha256.Size]byte
	Incarnation string
	RunID       string
}

type rebuildCheckpoint struct {
	Scope rebuildScope
	RebuildProgress
	LastID string
}

func (s *Store) startRebuild(ctx context.Context, opts RebuildOptions) (rebuildCheckpoint, error) {
	var cp rebuildCheckpoint
	if opts.CheckpointFile == "" {
		if opts.RunID != "" || opts.Resume {
			return cp, errors.New("rebuild needs a checkpoint file for run ID or resume")
		}
		return cp, nil
	}
	if !document.ValidMessagingName(opts.RunID) {
		return cp, errors.New("checkpointing requires a valid rebuild run ID")
	}
	topic, partitions := s.ProjectionFeed()
	if topic == "" || s.messages == nil {
		return cp, document.ErrChangeFeedNotReady
	}
	state, err := s.messages.Inspect(ctx, hitch.Subscription{TopicID: topic, Group: document.ProjectionGroup})
	if err != nil {
		return cp, projectionDeliveryError(err)
	}
	if !state.GetExists() || state.Partitions != partitions || len(state.Incarnation) == 0 || len(state.Incarnation) > 64 {
		return cp, document.ErrChangeFeedNotReady
	}
	s.telemetry.InspectAt(0, state, time.Now())
	if err := ctx.Err(); err != nil {
		return cp, err
	}
	scope := rebuildScope{
		Format: 1, Keyspace: s.space.Name(), Manifest: sha256.Sum256(s.catalog),
		Incarnation: hex.EncodeToString(state.Incarnation), RunID: opts.RunID,
	}
	if !opts.Resume {
		cp.Scope = scope
		return cp, cp.save(opts.CheckpointFile, true)
	}
	if err := cp.load(opts.CheckpointFile); err != nil {
		return cp, err
	}
	if cp.Scope != scope {
		return cp, errors.New("rebuild checkpoint does not match namespace history or run ID")
	}
	last := document.Key{Collection: cp.Collection, ID: cp.LastID}
	if cp.Pages == 0 {
		if cp.Records != 0 || last != (document.Key{}) {
			return cp, errors.New("invalid initial rebuild checkpoint")
		}
	} else if !last.Valid() || !s.projects(last.Collection) || cp.Records < cp.Pages || (cp.Records-1)/rebuildPageSize >= cp.Pages {
		return cp, errors.New("invalid rebuild checkpoint progress")
	}
	return cp, nil
}

// Checkpoints live in a private, operator-controlled directory. A checksum
// detects accidental damage. It does not authenticate the writer.
func (cp *rebuildCheckpoint) encode() ([]byte, error) {
	data, err := json.Marshal(cp)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return append(sum[:], data...), nil
}

func (cp *rebuildCheckpoint) load(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("expected a private regular rebuild checkpoint file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("rebuild checkpoint file changed while opening")
	}
	const maxSize = 2048
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return err
	}
	if len(data) <= sha256.Size || len(data) > maxSize || json.Unmarshal(data[sha256.Size:], cp) != nil {
		return errors.New("invalid rebuild checkpoint file")
	}
	want, err := cp.encode()
	if err != nil || !bytes.Equal(data, want) {
		return errors.New("corrupt rebuild checkpoint file")
	}
	return nil
}

// Sync the new file before publishing it. A failure after publication can
// leave either complete position on disk. Both are safe to resume.
func (cp *rebuildCheckpoint) save(path string, fresh bool) error {
	data, err := cp.encode()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".flashlight-rebuild-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if fresh {
		// Link, unlike Rename, never replaces an existing checkpoint.
		err = os.Link(f.Name(), path)
	} else {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
