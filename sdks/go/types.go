package sdk

import (
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Collection identifies a group of documents.
type Collection string

// ID identifies a document within its collection.
type ID string

// Index names a secondary index within a collection.
type Index string

// Key identifies one document.
type Key struct {
	Collection Collection
	ID         ID
}

func (key Key) toProto() *pb.DocumentKey {
	return &pb.DocumentKey{Collection: string(key.Collection), Id: string(key.ID)}
}

func fromProtoKey(key *pb.DocumentKey) Key {
	return Key{Collection: Collection(key.GetCollection()), ID: ID(key.GetId())}
}

func parseMicrosecondTime(raw *timestamppb.Timestamp) (time.Time, error) {
	if err := raw.CheckValid(); err != nil {
		return time.Time{}, err
	}
	if raw.GetNanos()%1000 != 0 {
		return time.Time{}, errors.New("timestamp must have microsecond precision")
	}
	return raw.AsTime(), nil
}

// Document contains a document's typed fields and server-assigned timestamps.
// UpdateTime increases for each Put of this key, even across deletion and
// recreation. Times on different keys can coincide or advance out of order.
type Document struct {
	Key        Key
	Fields     map[string]*Value
	UpdateTime time.Time
	CreateTime time.Time
	// ExpireTime selects physical cleanup. Enforce access expiry separately.
	ExpireTime *time.Time
}

func fromProtoDocument(msg *pb.Document) (Document, error) {
	key := msg.GetKey()
	if key == nil {
		return Document{}, errors.New("server returned a document without a key")
	}
	updated, err := parseMicrosecondTime(msg.GetUpdateTime())
	if err != nil {
		return Document{}, fmt.Errorf("invalid document update time: %w", err)
	}
	created, err := parseMicrosecondTime(msg.GetCreateTime())
	if err != nil {
		return Document{}, fmt.Errorf("invalid document create time: %w", err)
	}
	if created.After(updated) {
		return Document{}, errors.New("server returned a create time after the update time")
	}
	var expires *time.Time
	if raw := msg.GetExpireTime(); raw != nil {
		deadline, err := parseMicrosecondTime(raw)
		if err != nil {
			return Document{}, fmt.Errorf("invalid document expire time: %w", err)
		}
		expires = &deadline
	}
	return Document{
		ExpireTime: expires,
		Key:        fromProtoKey(key),
		Fields:     msg.GetFields(),
		UpdateTime: updated,
		CreateTime: created,
	}, nil
}

// Query selects a page in a named secondary index. Scalars use the generated
// Protobuf oneof variants and must match the declared types of the index.
type Query struct {
	Collection  Collection
	Index       Index
	EqualPrefix []*Scalar
	NextRange   *Range
	PageSize    uint32
	PageToken   string
	Mask        DocumentMask

	// AllowEventual permits reading an asynchronous index that can lag primary writes.
	AllowEventual bool
}

func (query Query) toProto() (*pb.QueryRequest, error) {
	mask, err := query.Mask.toOptionalProto()
	if err != nil {
		return nil, err
	}
	return &pb.QueryRequest{
		Collection:    string(query.Collection),
		Index:         string(query.Index),
		EqualPrefix:   query.EqualPrefix,
		NextRange:     query.NextRange,
		PageSize:      query.PageSize,
		PageToken:     query.PageToken,
		Mask:          mask,
		AllowEventual: query.AllowEventual,
	}, nil
}

// Page is a page of documents from List or Query.
type Page struct {
	Documents     []Document
	NextPageToken string
}

// BatchGetResult associates a requested key with its document. A nil Document
// means the key was missing.
type BatchGetResult struct {
	Key      Key
	Document *Document
}

func fromProtoBatchGetResult(msg *pb.BatchGetResult) (BatchGetResult, error) {
	switch result := msg.GetResult().(type) {
	case *pb.BatchGetResult_Found:
		doc, err := fromProtoDocument(result.Found)
		if err != nil {
			return BatchGetResult{}, err
		}
		return BatchGetResult{Key: doc.Key, Document: &doc}, nil
	case *pb.BatchGetResult_Missing:
		if result.Missing != nil {
			return BatchGetResult{Key: fromProtoKey(result.Missing)}, nil
		}
	}
	return BatchGetResult{}, errors.New("server returned an empty batch get result")
}

func fromProtoPage(messages []*pb.Document, nextPageToken string) (Page, error) {
	page := Page{Documents: make([]Document, len(messages)), NextPageToken: nextPageToken}
	for i, message := range messages {
		doc, err := fromProtoDocument(message)
		if err != nil {
			return Page{}, fmt.Errorf("page document %d: %w", i, err)
		}
		page.Documents[i] = doc
	}
	return page, nil
}

// Precondition restricts the document state in which an operation can succeed.
// Use Exists or UpdatedAt to construct one.
type Precondition struct {
	message pb.Precondition
}

// Exists requires the document to exist or be absent, according to exists.
func Exists(exists bool) *Precondition {
	return &Precondition{message: pb.Precondition{
		ConditionType: &pb.Precondition_Exists{Exists: exists},
	}}
}

// UpdatedAt requires an existing document with the given update time.
func UpdatedAt(updateTime time.Time) *Precondition {
	return &Precondition{message: pb.Precondition{
		ConditionType: &pb.Precondition_UpdateTime{UpdateTime: timestamppb.New(updateTime)},
	}}
}

func (condition *Precondition) toProto() *pb.Precondition {
	if condition == nil {
		return nil
	}
	return &condition.message
}

// Operation is a condition or mutation that Apply executes as part of a batch.
type Operation struct {
	message *pb.Operation
}

// PutOperation creates a full replacement or insertion from a JSON object.
// A nil condition permits either.
func PutOperation(key Key, bodyJSON string, condition *Precondition) (Operation, error) {
	return jsonWriteOperation(key, bodyJSON, nil, condition)
}

// PatchOperation applies the fields selected by mask from a JSON object.
// A selected field missing from the object is deleted.
func PatchOperation(key Key, bodyJSON string, mask DocumentMask, condition *Precondition) (Operation, error) {
	updateMask, err := mask.toProto()
	if err != nil {
		return Operation{}, err
	}
	return jsonWriteOperation(key, bodyJSON, updateMask, condition)
}

// TypedPutOperation creates a full replacement or insertion with explicit
// Protobuf types, including calendar dates and timestamps.
func TypedPutOperation(key Key, body *MapValue, condition *Precondition) Operation {
	return putOperation(key, body, nil, condition)
}

// TypedPatchOperation applies the fields selected by mask with explicit Protobuf types.
// A malformed mask path returns INVALID_ARGUMENT.
func TypedPatchOperation(key Key, body *MapValue, mask DocumentMask, condition *Precondition) (Operation, error) {
	updateMask, err := mask.toProto()
	if err != nil {
		return Operation{}, err
	}
	return putOperation(key, body, updateMask, condition), nil
}

func jsonWriteOperation(key Key, bodyJSON string, mask *pb.DocumentMask, condition *Precondition) (Operation, error) {
	body, err := pb.ParseJSONObject([]byte(bodyJSON))
	if err != nil {
		return Operation{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("parse document JSON: %w", err))
	}
	return putOperation(key, body, mask, condition), nil
}

func putOperation(key Key, body *MapValue, mask *pb.DocumentMask, condition *Precondition) Operation {
	return Operation{message: &pb.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change: &pb.Operation_Put{Put: &pb.Put{
			Body:       body,
			UpdateMask: mask,
		}},
	}}
}

// WithTTL returns a new full Put selected for physical cleanup at or after
// deadline. Requires a collection enrolled at initialization. Use an exact
// microsecond deadline. A full Put without WithTTL removes the selection.
// Patches preserve it. Reads can still see expired documents until deletion.
func (op Operation) WithTTL(deadline time.Time) (Operation, error) {
	put := op.message.GetPut()
	t := timestamppb.New(deadline)
	if put == nil || put.GetUpdateMask() != nil || !t.IsValid() || t.Nanos%1000 != 0 {
		return Operation{}, connect.NewError(connect.CodeInvalidArgument, errors.New("Document TTL requires a full Put and a valid microsecond timestamp"))
	}
	return Operation{message: &pb.Operation{
		Key: op.message.Key, CurrentDocument: op.message.CurrentDocument,
		Change: &pb.Operation_Put{Put: &pb.Put{Body: put.Body, ExpireTime: t}},
	}}, nil
}

// DeleteOperation creates a conditional deletion in a batch.
func DeleteOperation(key Key, condition *Precondition) Operation {
	return Operation{message: &pb.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change:          &pb.Operation_Delete{Delete: &pb.Delete{}},
	}}
}

// CheckOperation guards the state of a document without changing it.
// The condition is required.
func CheckOperation(key Key, condition *Precondition) Operation {
	return Operation{message: &pb.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change:          &pb.Operation_Check{Check: &pb.Check{}},
	}}
}
