package document

import (
	"errors"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/internal/shape"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	MaxCollectionBytes = 64
	MaxIDBytes         = 256
	MaxBodyBytes       = 256 << 10
	MaxValueDepth      = shape.MaxValueDepth
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrResourceLimit   = errors.New("resource limit exceeded")
	ErrAlreadyExists   = errors.New("document already exists")
	ErrNotFound        = errors.New("document not found")
	ErrConflict        = errors.New("document update time does not match")
	ErrUnavailable     = errors.New("namespace unavailable")
	ErrUnknownCommit   = errors.New("commit outcome is unknown")
)

type Key struct {
	Collection string
	ID         string
}

func KeyFromProto(key *pb.DocumentKey) Key {
	return Key{Collection: key.GetCollection(), ID: key.GetId()}
}

// UpdateTime is a Protobuf Timestamp represented in whole Unix microseconds.
type UpdateTime int64

const (
	MinUpdateTime UpdateTime = -62135596800000000
	MaxUpdateTime UpdateTime = 253402300799999999
)

func ParseUpdateTime(timestamp *timestamppb.Timestamp) (UpdateTime, error) {
	if timestamp.CheckValid() != nil || timestamp.GetNanos()%1000 != 0 {
		return 0, ErrInvalidArgument
	}
	return UpdateTime(timestamp.GetSeconds()*1_000_000 + int64(timestamp.GetNanos())/1000), nil
}

func (t UpdateTime) Valid() bool {
	return MinUpdateTime <= t && t <= MaxUpdateTime
}

func (t UpdateTime) Proto() *timestamppb.Timestamp {
	return timestamppb.New(time.UnixMicro(int64(t)))
}

type Document = pb.Document

type OperationKind uint8

const (
	Put OperationKind = iota + 1
	Delete
	Check
)

type PreconditionKind uint8

const (
	ExistsCondition PreconditionKind = iota + 1
	UpdateTimeCondition
)

type Precondition struct {
	Kind       PreconditionKind
	Exists     bool
	UpdateTime UpdateTime
}

func (p *Precondition) valid() bool {
	if p == nil {
		return true
	}
	return p.Kind == ExistsCondition || p.Kind == UpdateTimeCondition && p.UpdateTime.Valid()
}

type Operation struct {
	Key          Key
	Kind         OperationKind
	Body         *pb.MapValue
	Precondition *Precondition
	UpdateMask   *FieldMask
	ExpireTime   *UpdateTime
}

// Check evaluates an operation against the committed version of its key.
func (op Operation) Check(current UpdateTime, exists bool) error {
	condition := op.Precondition
	if condition == nil {
		if op.Kind == Check {
			return ErrInvalidArgument
		}
		return nil
	}
	switch condition.Kind {
	case ExistsCondition:
		if exists != condition.Exists {
			if exists {
				return ErrAlreadyExists
			}
			return ErrNotFound
		}
	case UpdateTimeCondition:
		if !exists {
			return ErrNotFound
		}
		if current != condition.UpdateTime {
			return ErrConflict
		}
	default:
		return ErrInvalidArgument
	}
	return nil
}

type LookupResult struct {
	Key      Key
	Document *Document
	Found    bool
}

func (k Key) Valid() bool {
	return validName(k.Collection, MaxCollectionBytes) && validName(k.ID, MaxIDBytes)
}

func validName(value string, maxBytes int) bool {
	if len(value) == 0 || len(value) > maxBytes {
		return false
	}
	for i := range len(value) {
		c := value[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case c == '.', c == '_', c == '~', c == '-':
		default:
			return false
		}
	}
	return true
}
