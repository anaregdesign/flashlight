package hitchstore

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

const (
	documentPrefix              = 1
	markerPrefix           byte = 0
	initialUpdateTime           = document.MinUpdateTime - 1
	maxDocumentRecordBytes      = document.MaxBodyBytes + document.MaxCollectionBytes + document.MaxIDBytes + 96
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
		return 0, fmt.Errorf("document update time exhausted: %w", document.ErrResourceLimit)
	}
	return max(document.UpdateTime(now.UnixMicro()), last+1), nil
}

// A missing key and a deletion marker both look absent to callers. A marker
// retains the last Put time so that an old precondition cannot match a recreation.
type documentRow struct {
	live *document.Document
	last document.UpdateTime
}

func deletionMarker(last document.UpdateTime) []byte {
	return binary.BigEndian.AppendUint64([]byte{markerPrefix}, uint64(last))
}

func decodeRow(record *hitch.Record, key document.Key, encoded []byte) (documentRow, error) {
	if record == nil {
		return documentRow{last: initialUpdateTime}, nil
	}
	data := record.GetValue()
	// Zero cannot begin a Protobuf field. Covering records use decodeRecord
	// directly and must always contain a live Document.
	if len(data) != 0 && data[0] == markerPrefix {
		if len(data) != 9 || !bytes.Equal(record.GetKey(), encoded) || !key.Valid() {
			return documentRow{}, errors.New("invalid stored deletion marker")
		}
		last := document.UpdateTime(binary.BigEndian.Uint64(data[1:]))
		if !last.Valid() {
			return documentRow{}, errors.New("invalid deletion marker time")
		}
		return documentRow{last: last}, nil
	}
	live, err := decodeRecord(record, key, encoded)
	if err != nil {
		return documentRow{}, err
	}
	return documentRow{live: live, last: document.UpdateTime(live.UpdateTime.AsTime().UnixMicro())}, nil
}

func encodeDocument(key document.Key, created, updated document.UpdateTime, body *pb.MapValue, expires *document.UpdateTime) ([]byte, error) {
	doc := &document.Document{
		Key:    &pb.DocumentKey{Collection: key.Collection, Id: key.ID},
		Fields: body.GetFields(), CreateTime: created.Proto(), UpdateTime: updated.Proto(),
	}
	if expires != nil {
		doc.ExpireTime = expires.Proto()
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(doc)
}

func decodeRecord(record *hitch.Record, key document.Key, encoded []byte) (*document.Document, error) {
	data := record.GetValue()
	if !bytes.Equal(record.GetKey(), encoded) || len(data) == 0 || len(data) > maxDocumentRecordBytes {
		return nil, errors.New("invalid stored document record")
	}
	doc := new(document.Document)
	options := proto.UnmarshalOptions{RecursionLimit: 3*document.MaxValueDepth + 4}
	if err := options.Unmarshal(data, doc); err != nil {
		return nil, fmt.Errorf("decode stored document: %w", err)
	}
	if doc.ExpireTime != nil {
		if _, err := document.ParseUpdateTime(doc.ExpireTime); err != nil {
			return nil, errors.New("invalid stored Document TTL")
		}
	}
	created, createErr := document.ParseUpdateTime(doc.GetCreateTime())
	updated, updateErr := document.ParseUpdateTime(doc.GetUpdateTime())
	if !key.Valid() || document.KeyFromProto(doc.GetKey()) != key || createErr != nil || updateErr != nil || created > updated {
		return nil, errors.New("invalid stored document metadata")
	}
	if err := document.ValidateBody(&pb.MapValue{Fields: doc.Fields}); err != nil {
		// Stored corruption is not a client input error.
		return nil, fmt.Errorf("invalid stored document body: %v", err)
	}
	return doc, nil
}
