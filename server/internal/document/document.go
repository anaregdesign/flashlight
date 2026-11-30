package document

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const (
	MaxCollectionBytes = 64
	MaxIDBytes         = 256
	MaxBodyBytes       = 256 << 10
	MaxJSONDepth       = 32
	RevisionBytes      = 16
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrResourceLimit   = errors.New("resource limit exceeded")
	ErrAlreadyExists   = errors.New("document already exists")
	ErrNotFound        = errors.New("document not found")
	ErrConflict        = errors.New("document revision does not match")
	ErrUnavailable     = errors.New("database unavailable")
	ErrUnknownCommit   = errors.New("commit outcome is unknown")
)

type Key struct {
	Collection string
	ID         string
}

type Revision [RevisionBytes]byte

func ParseRevision(encoded []byte) (Revision, error) {
	if len(encoded) != RevisionBytes {
		return Revision{}, ErrInvalidArgument
	}
	return Revision(encoded), nil
}

type Document struct {
	Key      Key
	Body     []byte
	Revision Revision
}

type OperationKind uint8

const (
	PutIfAbsent OperationKind = iota + 1
	PutIfRevisionMatches
	Delete
	CheckRevision
)

type Operation struct {
	Key      Key
	Kind     OperationKind
	Body     []byte
	Expected Revision
}

// Check evaluates an operation against the committed version of its key.
func (op Operation) Check(current Revision, exists bool) error {
	if op.Kind == PutIfAbsent {
		if exists {
			return ErrAlreadyExists
		}
		return nil
	}
	if !exists {
		return ErrNotFound
	}
	if current != op.Expected {
		return ErrConflict
	}
	return nil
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

func validateBody(body []byte) error {
	if len(body) > MaxBodyBytes {
		return ErrResourceLimit
	}
	if !utf8.Valid(body) {
		return ErrInvalidArgument
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return ErrInvalidArgument
	}
	if err := validateContainer(decoder, '{', 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrInvalidArgument
	}
	return nil
}

func validateContainer(decoder *json.Decoder, opening json.Delim, depth int) error {
	if depth > MaxJSONDepth {
		return ErrResourceLimit
	}
	var keys map[string]struct{}
	if opening == '{' {
		keys = make(map[string]struct{})
	}
	for decoder.More() {
		if keys != nil {
			token, err := decoder.Token()
			name, ok := token.(string)
			if err != nil || !ok {
				return ErrInvalidArgument
			}
			if _, duplicate := keys[name]; duplicate {
				return ErrInvalidArgument
			}
			keys[name] = struct{}{}
		}
		value, err := decoder.Token()
		if err != nil {
			return ErrInvalidArgument
		}
		if nested, ok := value.(json.Delim); ok {
			if err := validateContainer(decoder, nested, depth+1); err != nil {
				return err
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return ErrInvalidArgument
	}
	return nil
}
