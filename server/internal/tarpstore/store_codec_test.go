package tarpstore

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
	"google.golang.org/protobuf/proto"
)

func TestStoredDocumentCodecAndTimes(t *testing.T) {
	key := document.Key{Collection: "orders", ID: "one"}
	body := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
		"count": {Kind: &flashlightv1.Value_IntegerValue{IntegerValue: 4}},
	}}
	createTime, updateTime := document.UpdateTime(-1), document.UpdateTime(0)
	record, err := encode(key, createTime, updateTime, body)
	if err != nil {
		t.Fatal(err)
	}

	// The entire stored value is a standard Protobuf Document.
	var plain document.Document
	if err := proto.Unmarshal(record, &plain); err != nil {
		t.Fatal(err)
	}
	parsed, err := (documentCodec{}).Decode(record)
	if err != nil || !proto.Equal(parsed, &plain) || parsed.GetFields()["count"].GetIntegerValue() != 4 {
		t.Fatalf("decode typed Document: %v, %v", parsed, err)
	}
	if readDocumentTime(t, parsed.GetCreateTime()) != createTime || readDocumentTime(t, parsed.GetUpdateTime()) != updateTime {
		t.Fatalf("unexpected timestamps: %v", parsed)
	}
	if err := validateDocumentIdentity(document.Key{Collection: key.Collection, ID: "another"}, parsed); !errors.Is(err, errInvalidDocumentRecord) {
		t.Fatalf("stored document identity was not checked: %v", err)
	}
	for _, bad := range [][]byte{nil, append(record, 0x22, 0x01)} {
		if _, err := (documentCodec{}).Decode(bad); !errors.Is(err, errInvalidDocumentRecord) {
			t.Fatalf("malformed record accepted: %v", err)
		}
	}
	plain.CreateTime = document.UpdateTime(2).Proto()
	if _, err := (documentCodec{}).Encode(&plain); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("invalid timestamp ordering accepted: %v", err)
	}
}

func TestMonotonicStoreUpdateTime(t *testing.T) {
	ctx := t.Context()
	options := Options{}
	dir := filepath.Join(t.TempDir(), "db")
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	store, err := options.OpenExistingWithObserver(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.db.GetContext(ctx, updateTimeKey); !errors.Is(err, tarp.ErrNotFound) {
		t.Fatalf("new database has a stored update time: %v", err)
	}
	store.now = func() time.Time { return time.UnixMicro(-1) }
	a := document.Key{Collection: "orders", ID: "a"}
	b := document.Key{Collection: "orders", ID: "b"}
	body := &flashlightv1.MapValue{}
	create := func(key document.Key) document.Operation {
		return document.Operation{Kind: document.Put, Precondition: missingDocumentCondition(), Key: key, Body: body}
	}
	replace := func(key document.Key, expected document.UpdateTime) document.Operation {
		return document.Operation{Kind: document.Put, Key: key, Body: body, Precondition: matchingUpdateTime(expected)}
	}
	service := document.NewService(store)
	if got := mustApply(t, service, create(a), create(b)); !slices.Equal(got, []document.UpdateTime{-1, -1}) {
		t.Fatalf("create times = %v, want [-1 -1]", got)
	}
	if _, err := service.Apply(ctx, []document.Operation{replace(a, -1), create(b)}); !errors.Is(err, document.ErrAlreadyExists) {
		t.Fatalf("second precondition error = %v", err)
	}
	if got := mustApply(t, service, replace(a, -1)); !slices.Equal(got, []document.UpdateTime{0}) {
		t.Fatalf("update time after failed batch = %v, want epoch", got)
	}
	if doc, err := service.Get(ctx, a); err != nil || readDocumentTime(t, doc.GetCreateTime()) != -1 || readDocumentTime(t, doc.GetUpdateTime()) != 0 {
		t.Fatalf("updated document times = %+v, %v", doc, err)
	}
	mustApply(t, service, document.Operation{Kind: document.Delete, Key: a, Precondition: matchingUpdateTime(0)})
	if got := mustApply(t, service, create(a)); !slices.Equal(got, []document.UpdateTime{1}) {
		t.Fatalf("recreate time = %v, want [1]", got)
	}
	if doc, err := service.Get(ctx, a); err != nil || readDocumentTime(t, doc.GetCreateTime()) != 1 || readDocumentTime(t, doc.GetUpdateTime()) != 1 {
		t.Fatalf("recreated document times = %+v, %v", doc, err)
	}
	if _, err := service.Apply(ctx, []document.Operation{{Kind: document.Check, Key: a, Precondition: matchingUpdateTime(0)}}); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("stale timestamp after recreation = %v", err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := options.OpenExistingWithObserver(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	store = reopened
	store.now = func() time.Time { return time.UnixMicro(-100) }
	service = document.NewService(store)
	if got := mustApply(t, service, replace(a, 1)); !slices.Equal(got, []document.UpdateTime{2}) {
		t.Fatalf("update time after reopen and clock rollback = %v, want [2]", got)
	}

	apply := store.apply
	store.apply = func(batch *tarp.WriteBatch) error {
		if err := apply(batch); err != nil {
			return err
		}
		return &tarp.OpError{Operation: "apply", Outcome: tarp.Committed, Err: errors.New("injected post-commit failure")}
	}
	if got := mustApply(t, service, replace(a, 2)); !slices.Equal(got, []document.UpdateTime{3}) {
		t.Fatalf("committed update time with diagnostic error = %v, want [3]", got)
	}
	store.apply = apply
	if got := mustApply(t, service, replace(a, 3)); !slices.Equal(got, []document.UpdateTime{4}) {
		t.Fatalf("next update time after committed diagnostic error = %v, want [4]", got)
	}
}

func TestStoreUpdateTimeLimits(t *testing.T) {
	store := Store{
		now:            func() time.Time { return time.UnixMicro(int64(document.MaxUpdateTime)) },
		lastUpdateTime: document.MaxUpdateTime - 1,
	}
	if got, err := store.nextUpdateTime(); got != document.MaxUpdateTime || err != nil {
		t.Fatalf("last representable update time = %d, %v", got, err)
	}
	store.lastUpdateTime = document.MaxUpdateTime
	if _, err := store.nextUpdateTime(); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("exhausted update time error = %v", err)
	}
	store.lastUpdateTime = initialUpdateTime
	store.now = func() time.Time { return time.UnixMicro(int64(document.MaxUpdateTime + 1)) }
	if _, err := store.nextUpdateTime(); !errors.Is(err, document.ErrUnavailable) {
		t.Fatalf("out-of-range clock error = %v", err)
	}
}
