package hitchstore

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	"google.golang.org/protobuf/proto"
)

const (
	documentPrefix         = 1
	clockSize              = 8
	initialUpdateTime      = document.MinUpdateTime - 1
	maxDocumentRecordBytes = document.MaxBodyBytes + document.MaxCollectionBytes + document.MaxIDBytes + 64
)

func collectionPrefix(collection string) []byte {
	return append([]byte{documentPrefix, byte(len(collection))}, collection...)
}

func storageKey(key document.Key) []byte {
	return append(collectionPrefix(key.Collection), key.ID...)
}

func afterKey(key []byte) []byte { return append(bytes.Clone(key), 0) }

func prefixEnd(prefix []byte) []byte {
	end := bytes.Clone(prefix)
	for i := len(end) - 1; i >= 0; i-- {
		if end[i] != 0xff {
			end[i]++
			return end[:i+1]
		}
	}
	return nil
}

func nextTime(now time.Time, last document.UpdateTime) (document.UpdateTime, error) {
	if year := now.UTC().Year(); year < 1 || year > 9999 {
		return 0, fmt.Errorf("clock outside supported timestamp range: %w", document.ErrUnavailable)
	}
	if last == document.MaxUpdateTime {
		return 0, fmt.Errorf("database update time exhausted: %w", document.ErrResourceLimit)
	}
	return max(document.UpdateTime(now.UnixMicro()), last+1), nil
}

func decodeClock(record *kv.Record) (document.UpdateTime, error) {
	if record == nil {
		return initialUpdateTime, nil
	}
	data := record.GetValue()
	if !bytes.Equal(record.GetKey(), clockKey) || len(data) != clockSize {
		return 0, errors.New("invalid stored database update time")
	}
	value := document.UpdateTime(binary.BigEndian.Uint64(data))
	if !value.Valid() {
		return 0, errors.New("invalid stored database update time")
	}
	return value, nil
}

func encodeDocument(key document.Key, created, updated document.UpdateTime, body *flashlightv1.MapValue) ([]byte, error) {
	return proto.MarshalOptions{Deterministic: true}.Marshal(&document.Document{
		Key:    &flashlightv1.DocumentKey{Collection: key.Collection, Id: key.ID},
		Fields: body.GetFields(), CreateTime: created.Proto(), UpdateTime: updated.Proto(),
	})
}

func decodeRecord(record *kv.Record, key document.Key, encoded []byte) (*document.Document, error) {
	data := record.GetValue()
	if !bytes.Equal(record.GetKey(), encoded) || len(data) == 0 || len(data) > maxDocumentRecordBytes {
		return nil, errors.New("invalid stored document record")
	}
	doc := new(document.Document)
	options := proto.UnmarshalOptions{RecursionLimit: 3*document.MaxValueDepth + 4}
	if err := options.Unmarshal(data, doc); err != nil {
		return nil, fmt.Errorf("decode stored document: %w", err)
	}
	created, createErr := document.ParseUpdateTime(doc.GetCreateTime())
	updated, updateErr := document.ParseUpdateTime(doc.GetUpdateTime())
	if !key.Valid() || document.KeyFromProto(doc.GetKey()) != key || createErr != nil || updateErr != nil || created > updated {
		return nil, errors.New("invalid stored document metadata")
	}
	if err := document.ValidateBody(&flashlightv1.MapValue{Fields: doc.Fields}); err != nil {
		// Stored corruption is not a client input error.
		return nil, fmt.Errorf("invalid stored document body: %v", err)
	}
	return doc, nil
}
