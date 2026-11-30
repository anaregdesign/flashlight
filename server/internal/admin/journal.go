package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	operationVersion = 1
	// A record can contain four 1 KiB field paths and an actor identity, all
	// with bytes escaped by the JSON encoder.
	maxRecordBytes = 64 << 10
)

type operationRecord struct {
	Version   int       `json:"version"`
	Operation Operation `json:"operation"`
}

func lockDirectory(dir string) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(dir, "LOCK"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, fmt.Errorf("open maintenance lock: %w", err)
	}
	info, err := lock.Stat()
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(errors.New("maintenance lock is not a regular file"), lock.Close())
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			err = errors.Join(ErrBusy, err)
		}
		return nil, errors.Join(err, lock.Close())
	}
	return lock, nil
}

func ensureDirectory(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("maintenance path is not a directory")
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (m *Manager) load() error {
	info, err := os.Lstat(m.operationDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("maintenance operation journal is not a directory")
	}
	entries, err := os.ReadDir(m.operationDir)
	if err != nil {
		return err
	}
	active := false
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".operation-") && entry.Type().IsRegular() {
			// Crash residue from an unpublished replacement.
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if id == name || !validID(id) || !entry.Type().IsRegular() {
			return errors.New("unexpected entry in the maintenance operation journal")
		}
		op, err := readOperation(filepath.Join(m.operationDir, name))
		if err != nil {
			return fmt.Errorf("read maintenance operation %s: %w", id, err)
		}
		if op.ID != id || !validStoredOperation(op) {
			return fmt.Errorf("invalid maintenance operation %s", id)
		}
		if op.Kind == KindVerifyBackup {
			source, exists := m.operations[op.BackupID]
			if !exists || source.Kind != KindBackup ||
				(op.Backup != nil && !op.Backup.CreatedAt.Equal(source.StartedAt)) {
				return fmt.Errorf("invalid backup reference in maintenance operation %s", id)
			}
		}
		key := requestKey{actor: op.Actor, id: op.RequestID}
		if _, exists := m.requests[key]; exists {
			return errors.New("duplicate request in the maintenance operation journal")
		}
		if op.State == StateRunning {
			if active {
				return errors.New("multiple active operations in the maintenance operation journal")
			}
			active = true
		}
		m.operations[id] = op
		m.operationIDs = append(m.operationIDs, id)
		m.requests[key] = id
	}
	return nil
}

func readOperation(path string) (Operation, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Operation{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Operation{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxRecordBytes {
		return Operation{}, errors.New("invalid maintenance operation file")
	}
	decoder := json.NewDecoder(io.LimitReader(f, maxRecordBytes))
	decoder.DisallowUnknownFields()
	var record operationRecord
	if err := decoder.Decode(&record); err != nil {
		return Operation{}, err
	}
	if record.Version != operationVersion {
		return Operation{}, errors.New("unsupported maintenance operation format")
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return Operation{}, errors.New("trailing data in maintenance operation file")
	}
	return record.Operation, nil
}

func validStoredOperation(op Operation) bool {
	if !validID(op.ID) || !validRequestID(op.RequestID) || !validActor(op.Actor) || op.StartedAt.IsZero() {
		return false
	}
	if op.Kind == KindBackup {
		if op.BackupID != op.ID || op.Index != nil {
			return false
		}
	} else if validateTarget(op.Kind, op.BackupID, op.Index) != nil {
		return false
	}
	if op.Compaction != nil && (op.Kind != KindCompaction ||
		op.Compaction.UnlinkedBytes < 0 || op.Compaction.PinnedRetiredDataBytes < 0) {
		return false
	}
	if op.Backup != nil && ((op.Kind != KindBackup && op.Kind != KindVerifyBackup) || op.Backup.ID != op.BackupID ||
		op.Backup.CreatedAt.IsZero() || op.Backup.VerifiedAt.Before(op.Backup.CreatedAt) ||
		(op.Kind == KindBackup && !op.Backup.CreatedAt.Equal(op.StartedAt))) {
		return false
	}
	if op.State == StateRunning {
		return op.FinishedAt.IsZero() && op.ErrorCode == "" && op.Backup == nil && op.Compaction == nil
	}
	if op.FinishedAt.IsZero() || op.FinishedAt.Before(op.StartedAt) {
		return false
	}
	switch op.State {
	case StateSucceeded:
		if op.ErrorCode != "" {
			return false
		}
		if op.Index != nil {
			return true
		}
		if op.Kind == KindCompaction {
			return op.Compaction != nil
		}
		return op.Backup != nil
	case StateFailed:
		if op.Backup != nil {
			return false
		}
		switch op.ErrorCode {
		case "index_exists", "index_not_found", "index_incompatible", "index_limit":
			return op.Index != nil
		case "committed_with_error", "deadline_exceeded", "insufficient_space", "image_not_found",
			"storage_unavailable", "storage_busy", "operation_failed":
			return true
		}
	case StateInterrupted:
		if op.Backup != nil {
			return false
		}
		switch op.ErrorCode {
		case "outcome_unknown", "interrupted", "server_restarted":
			return true
		}
	}
	return false
}

func writeOperation(ctx context.Context, dir string, op Operation) error {
	f, err := os.CreateTemp(dir, ".operation-")
	if err != nil {
		return err
	}
	temporary := f.Name()
	defer func() { _ = os.Remove(temporary) }()
	if err := json.NewEncoder(f).Encode(operationRecord{Version: operationVersion, Operation: op}); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	// Before rename, cancellation only leaves the unpublished temporary file.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(temporary, filepath.Join(dir, op.ID+".json")); err != nil {
		return err
	}
	return syncDirectory(dir)
}
