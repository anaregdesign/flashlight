// Package admin owns Flashlight's asynchronous maintenance operations.
package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

type Kind string

const (
	KindBackup       Kind = "backup"
	KindVerifyBackup Kind = "verify_backup"
	KindCompaction   Kind = "compaction"
	KindCreateIndex  Kind = "create_index"
	KindRebuildIndex Kind = "rebuild_index"
	KindDropIndex    Kind = "drop_index"
)

type State string

const (
	StateRunning     State = "running"
	StateSucceeded   State = "succeeded"
	StateFailed      State = "failed"
	StateInterrupted State = "interrupted"
)

var (
	ErrInvalidArgument   = errors.New("invalid maintenance request")
	ErrNotFound          = errors.New("maintenance record not found")
	ErrConflict          = errors.New("request ID already used for a different operation")
	ErrBusy              = errors.New("a maintenance operation is already running")
	ErrUnavailable       = errors.New("maintenance is unavailable")
	ErrInsufficientSpace = errors.New("insufficient maintenance space")
	ErrUncertain         = errors.New("maintenance publication outcome is unknown")
	ErrCommitted         = errors.New("maintenance committed with an error")
	ErrIndexExists       = errors.New("index already exists")
	ErrIndexNotFound     = errors.New("index not found")
	ErrIndexIncompatible = errors.New("stored document cannot be indexed")
	ErrIndexLimit        = errors.New("collection index limit reached")
)

type BackupInfo struct {
	Sequence uint64
	LiveKeys uint64
}

type CompactionResult struct {
	UnlinkedBytes          int64
	PinnedRetiredDataBytes int64
}

type Backup struct {
	ID         string
	CreatedAt  time.Time
	VerifiedAt time.Time
	Info       BackupInfo
}

type Operation struct {
	ID         string
	RequestID  string
	Actor      string
	Kind       Kind
	State      State
	BackupID   string                    `json:",omitempty"`
	Index      *document.IndexDefinition `json:",omitempty"`
	StartedAt  time.Time
	FinishedAt time.Time         `json:",omitzero"`
	ErrorCode  string            `json:",omitempty"`
	Backup     *Backup           `json:",omitempty"`
	Compaction *CompactionResult `json:",omitempty"`
}

// StorageStatus is a point-in-time view of space and automatic reclamation.
type StorageStatus struct {
	Fenced                   bool
	SelectedDataBytes        uint64
	AvailableBytes           uint64
	WriteReserveBytes        uint64
	PendingReclaimDataBytes  uint64
	PinnedRetiredDataBytes   uint64
	CompactionDeferredReason string
	CompactionFailed         bool
}

// Backend operates on the running store and immutable backup directories.
type Backend interface {
	Backup(ctx context.Context, destination string) error
	VerifyBackup(ctx context.Context, source string) (BackupInfo, error)
	Compact(ctx context.Context) (CompactionResult, error)
	CreateIndex(ctx context.Context, index document.IndexDefinition) error
	RebuildIndex(ctx context.Context, collection, name string) error
	DropIndex(ctx context.Context, collection, name string) error
}

type requestKey struct {
	actor string
	id    string
}

type journalMutex chan struct{}

func (m journalMutex) Lock()   { m <- struct{}{} }
func (m journalMutex) Unlock() { <-m }

func (m journalMutex) LockContext(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m <- struct{}{}:
	}
	if err := ctx.Err(); err != nil {
		m.Unlock()
		return err
	}
	return nil
}

// Manager journals requests before execution and retains terminal outcomes for
// idempotent retries. Only one maintenance job uses the backend at a time.
type Manager struct {
	backend      Backend
	operationDir string
	backupDir    string
	ownership    *os.File
	ctx          context.Context
	cancel       context.CancelFunc

	mu           journalMutex
	operations   map[string]Operation
	operationIDs []string // ascending operation ID
	requests     map[requestKey]string
	backups      map[string]Backup
	backupIDs    []string // ascending backup ID
	active       bool
	uncertain    bool
	persistErr   error

	worker   sync.WaitGroup
	close    sync.Once
	closeErr error
}

// Open takes exclusive ownership of a precreated maintenance directory.
func Open(dir string, backend Backend) (_ *Manager, err error) {
	if dir == "" || backend == nil {
		return nil, ErrInvalidArgument
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	ownership, err := lockDirectory(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, ownership.Close())
		}
	}()
	m := &Manager{
		backend:      backend,
		operationDir: filepath.Join(dir, "operations"),
		backupDir:    filepath.Join(dir, "backups"),
		ownership:    ownership,
		mu:           make(journalMutex, 1),
		operations:   make(map[string]Operation),
		requests:     make(map[requestKey]string),
		backups:      make(map[string]Backup),
	}
	if err = m.load(); err != nil {
		return nil, err
	}
	if err = ensureDirectory(m.operationDir); err != nil {
		return nil, err
	}
	if err = ensureDirectory(m.backupDir); err != nil {
		return nil, err
	}
	if err = syncDirectory(dir); err != nil {
		return nil, err
	}
	for _, id := range m.operationIDs {
		op := m.operations[id]
		if op.State == StateRunning {
			op.State = StateInterrupted
			op.ErrorCode = "server_restarted"
			op.FinishedAt = finishTime(op.StartedAt)
			if err = writeOperation(context.Background(), m.operationDir, op); err != nil {
				return nil, err
			}
			m.operations[id] = op
		}
		m.updateBackups(op)
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m, nil
}

// Start admits a job until journal publication begins. Once admitted, the
// work continues on the manager context and can be recovered by request ID.
func (m *Manager) Start(ctx context.Context, kind Kind, requestID, backupID, actor string) (Operation, error) {
	return m.start(ctx, Operation{Kind: kind, RequestID: requestID, BackupID: backupID, Actor: actor})
}

// StartIndex accepts a live index job. Rebuild and drop use only the index name
// and collection. Creation records the ordered field definition as well.
func (m *Manager) StartIndex(ctx context.Context, kind Kind, requestID string, index document.IndexDefinition, actor string) (Operation, error) {
	return m.start(ctx, Operation{Kind: kind, RequestID: requestID, Index: &index, Actor: actor})
}

func (m *Manager) start(ctx context.Context, op Operation) (Operation, error) {
	if !validRequestID(op.RequestID) || !validActor(op.Actor) {
		return Operation{}, ErrInvalidArgument
	}
	if err := validateTarget(op.Kind, op.BackupID, op.Index); err != nil {
		return Operation{}, err
	}

	if err := m.mu.LockContext(ctx); err != nil {
		return Operation{}, err
	}
	defer m.mu.Unlock()

	key := requestKey{actor: op.Actor, id: op.RequestID}
	if id, exists := m.requests[key]; exists {
		previous := m.operations[id]
		if previous.Kind != op.Kind || (op.Kind == KindVerifyBackup && previous.BackupID != op.BackupID) ||
			!equalIndex(previous.Index, op.Index) {
			return Operation{}, ErrConflict
		}
		return copyOperation(previous), nil
	}
	if op.Kind == KindCreateIndex {
		if err := op.Index.ValidateForCreation(); err != nil {
			return Operation{}, err
		}
	}
	if m.ctx.Err() != nil || m.persistErr != nil || (m.uncertain && op.Kind != KindVerifyBackup) {
		return Operation{}, ErrUnavailable
	}
	if m.active {
		return Operation{}, ErrBusy
	}

	now := time.Now().UTC()
	createdAt := now
	if op.Kind == KindVerifyBackup {
		source, exists := m.operations[op.BackupID]
		if !exists || source.Kind != KindBackup {
			return Operation{}, ErrNotFound
		}
		createdAt = source.StartedAt
	}
	op.ID = m.nextID(now)
	op.State = StateRunning
	op.StartedAt = now
	op.Index = copyIndex(op.Index)
	if op.Kind == KindBackup {
		op.BackupID = op.ID
	}
	if err := ctx.Err(); err != nil {
		return Operation{}, err
	}
	if err := writeOperation(ctx, m.operationDir, op); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Operation{}, err
		}
		m.persistErr = err
		return Operation{}, ErrUnavailable
	}
	m.operations[op.ID] = op
	m.operationIDs = append(m.operationIDs, op.ID)
	m.requests[key] = op.ID
	m.active = true
	m.worker.Go(func() { m.run(op, createdAt) })
	return copyOperation(op), nil
}

func (m *Manager) Get(ctx context.Context, id string) (Operation, error) {
	if !validID(id) {
		return Operation{}, ErrInvalidArgument
	}
	if err := m.mu.LockContext(ctx); err != nil {
		return Operation{}, err
	}
	defer m.mu.Unlock()
	op, ok := m.operations[id]
	if !ok {
		return Operation{}, ErrNotFound
	}
	return copyOperation(op), nil
}

func (m *Manager) List(ctx context.Context, after string, limit int) ([]Operation, string, error) {
	if !validPage(after, limit) {
		return nil, "", ErrInvalidArgument
	}
	if err := m.mu.LockContext(ctx); err != nil {
		return nil, "", err
	}
	defer m.mu.Unlock()
	start, end, next := page(m.operationIDs, after, limit)
	items := make([]Operation, 0, end-start)
	for i := end - 1; i >= start; i-- {
		items = append(items, copyOperation(m.operations[m.operationIDs[i]]))
	}
	return items, next, nil
}

func (m *Manager) ListBackups(ctx context.Context, after string, limit int) ([]Backup, string, error) {
	if !validPage(after, limit) {
		return nil, "", ErrInvalidArgument
	}
	if err := m.mu.LockContext(ctx); err != nil {
		return nil, "", err
	}
	start, end, next := page(m.backupIDs, after, limit)
	items := make([]Backup, 0, end-start)
	for i := end - 1; i >= start; i-- {
		items = append(items, m.backups[m.backupIDs[i]])
	}
	m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if dir, err := os.Lstat(m.backupDir); err != nil || !dir.IsDir() {
		return nil, "", ErrUnavailable
	}
	available := items[:0]
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		image, err := os.Lstat(filepath.Join(m.backupDir, item.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", ErrUnavailable
		}
		if image.IsDir() {
			available = append(available, item)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	return available, next, nil
}

// Close stops new admissions, cancels the worker and waits for it to record its
// outcome before releasing ownership of the maintenance directory.
func (m *Manager) Close() error {
	m.close.Do(func() {
		m.mu.Lock()
		m.cancel()
		m.mu.Unlock()
		m.worker.Wait()
		m.closeErr = errors.Join(m.persistErr, m.ownership.Close())
	})
	return m.closeErr
}

func (m *Manager) run(op Operation, createdAt time.Time) {
	var err error
	switch op.Kind {
	case KindBackup:
		destination := filepath.Join(m.backupDir, op.BackupID)
		err = m.backend.Backup(m.ctx, destination)
		if err == nil {
			op.Backup, err = m.verify(op.BackupID, createdAt)
		}
	case KindVerifyBackup:
		op.Backup, err = m.verify(op.BackupID, createdAt)
	case KindCompaction:
		var result CompactionResult
		result, err = m.backend.Compact(m.ctx)
		if err == nil || errors.Is(err, ErrCommitted) || result != (CompactionResult{}) {
			op.Compaction = &result
		}
	case KindCreateIndex:
		err = m.backend.CreateIndex(m.ctx, *op.Index)
	case KindRebuildIndex:
		err = m.backend.RebuildIndex(m.ctx, op.Index.Collection, op.Index.Name)
	case KindDropIndex:
		err = m.backend.DropIndex(m.ctx, op.Index.Collection, op.Index.Name)
	}

	op.State, op.ErrorCode = outcome(err)
	op.FinishedAt = finishTime(op.StartedAt)
	m.mu.Lock()
	defer m.mu.Unlock()
	if persistErr := writeOperation(context.Background(), m.operationDir, op); persistErr != nil {
		m.persistErr = persistErr
		op.State, op.ErrorCode = StateInterrupted, "record_unavailable"
		op.Backup, op.Compaction = nil, nil
	}
	m.uncertain = m.uncertain || errors.Is(err, ErrUncertain)
	m.operations[op.ID] = op
	m.updateBackups(op)
	m.active = false
}

func (m *Manager) verify(id string, createdAt time.Time) (*Backup, error) {
	source := filepath.Join(m.backupDir, id)
	info, err := os.Lstat(source)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("backup image is not a directory")
	}
	verified, err := m.backend.VerifyBackup(m.ctx, source)
	if err != nil {
		return nil, err
	}
	if err := syncDirectory(m.backupDir); err != nil {
		return nil, errors.Join(ErrUncertain, err)
	}
	return &Backup{ID: id, CreatedAt: createdAt, VerifiedAt: finishTime(createdAt), Info: verified}, nil
}

func (m *Manager) updateBackups(op Operation) {
	if op.Kind != KindBackup && op.Kind != KindVerifyBackup {
		return
	}
	i, exists := slices.BinarySearch(m.backupIDs, op.BackupID)
	if op.State == StateSucceeded {
		m.backups[op.BackupID] = *op.Backup
		if !exists {
			m.backupIDs = slices.Insert(m.backupIDs, i, op.BackupID)
		}
	} else if op.State != StateRunning && exists {
		delete(m.backups, op.BackupID)
		m.backupIDs = slices.Delete(m.backupIDs, i, i+1)
	}
}

func outcome(err error) (State, string) {
	switch {
	case err == nil:
		return StateSucceeded, ""
	case errors.Is(err, ErrCommitted):
		// Cleanup can have an unknown outcome after the requested change committed.
		return StateFailed, "committed_with_error"
	case errors.Is(err, ErrUncertain):
		return StateInterrupted, "outcome_unknown"
	case errors.Is(err, context.Canceled):
		return StateInterrupted, "interrupted"
	case errors.Is(err, context.DeadlineExceeded):
		return StateFailed, "deadline_exceeded"
	case errors.Is(err, ErrInsufficientSpace):
		return StateFailed, "insufficient_space"
	case errors.Is(err, ErrIndexExists):
		return StateFailed, "index_exists"
	case errors.Is(err, ErrIndexNotFound):
		return StateFailed, "index_not_found"
	case errors.Is(err, ErrIndexIncompatible):
		return StateFailed, "index_incompatible"
	case errors.Is(err, ErrIndexLimit):
		return StateFailed, "index_limit"
	case errors.Is(err, os.ErrNotExist):
		return StateFailed, "image_not_found"
	case errors.Is(err, ErrUnavailable):
		return StateFailed, "storage_unavailable"
	case errors.Is(err, ErrBusy):
		return StateFailed, "storage_busy"
	default:
		return StateFailed, "operation_failed"
	}
}

func (m *Manager) nextID(now time.Time) string {
	stamp := uint64(now.UnixNano())
	if count := len(m.operationIDs); count > 0 {
		previous, _ := strconv.ParseUint(m.operationIDs[count-1][:16], 16, 64)
		stamp = max(stamp, previous+1)
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	return fmt.Sprintf("%016x-%x", stamp, nonce)
}

func validID(id string) bool {
	if len(id) != 49 || id[16] != '-' {
		return false
	}
	for i, ch := range id {
		if i != 16 && !strings.ContainsRune("0123456789abcdef", ch) {
			return false
		}
	}
	return true
}

func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' ||
			ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

func validActor(actor string) bool {
	return len(actor) > 0 && len(actor) <= 2048 && utf8.ValidString(actor) &&
		strings.IndexFunc(actor, func(ch rune) bool { return unicode.IsControl(ch) || unicode.IsSpace(ch) }) < 0
}

func validateTarget(kind Kind, backupID string, index *document.IndexDefinition) error {
	switch kind {
	case KindBackup, KindCompaction:
		if backupID == "" && index == nil {
			return nil
		}
	case KindVerifyBackup:
		if validID(backupID) && index == nil {
			return nil
		}
	case KindCreateIndex:
		if backupID == "" && index != nil {
			return index.Validate()
		}
	case KindRebuildIndex, KindDropIndex:
		if backupID == "" && index != nil && len(index.Fields) == 0 {
			return document.ValidateIndexName(index.Collection, index.Name)
		}
	}
	return ErrInvalidArgument
}

func validPage(after string, limit int) bool {
	return (after == "" || validID(after)) && limit >= 0 && limit <= 100
}

func page(ids []string, after string, limit int) (start, end int, next string) {
	if limit == 0 {
		limit = 50
	}
	end = len(ids)
	if after != "" {
		end, _ = slices.BinarySearch(ids, after)
	}
	start = max(0, end-limit)
	if start != 0 {
		next = ids[start]
	}
	return start, end, next
}

func finishTime(start time.Time) time.Time {
	now := time.Now().UTC()
	if now.Before(start) {
		return start
	}
	return now
}

func copyOperation(op Operation) Operation {
	op.Index = copyIndex(op.Index)
	if op.Backup != nil {
		copy := *op.Backup
		op.Backup = &copy
	}
	if op.Compaction != nil {
		copy := *op.Compaction
		op.Compaction = &copy
	}
	return op
}

func copyIndex(index *document.IndexDefinition) *document.IndexDefinition {
	if index == nil {
		return nil
	}
	result := *index
	result.Fields = slices.Clone(index.Fields)
	for i := range result.Fields {
		result.Fields[i].Path = slices.Clone(result.Fields[i].Path)
	}
	return &result
}

func equalIndex(a, b *document.IndexDefinition) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Collection == b.Collection && a.Name == b.Name &&
		slices.EqualFunc(a.Fields, b.Fields, func(a, b document.IndexField) bool {
			return a.Type == b.Type && slices.Equal(a.Path, b.Path)
		})
}
