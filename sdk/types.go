package sdk

import (
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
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

func (key Key) toProto() *flashlightv1.DocumentKey {
	return &flashlightv1.DocumentKey{Collection: string(key.Collection), Id: string(key.ID)}
}

func fromProtoKey(key *flashlightv1.DocumentKey) Key {
	return Key{Collection: Collection(key.GetCollection()), ID: ID(key.GetId())}
}

// FieldPath identifies a field by its literal path segments.
type FieldPath []string

// DocumentMask selects fields by path. For reads, a nil mask returns all
// fields and a nonnil empty mask returns only the key and timestamps.
type DocumentMask []FieldPath

func (mask DocumentMask) toProto() *flashlightv1.DocumentMask {
	paths := make([]*flashlightv1.FieldPath, len(mask))
	for i, path := range mask {
		paths[i] = &flashlightv1.FieldPath{Segments: path}
	}
	return &flashlightv1.DocumentMask{FieldPaths: paths}
}

func (mask DocumentMask) toOptionalProto() *flashlightv1.DocumentMask {
	if mask == nil {
		return nil
	}
	return mask.toProto()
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
type Document struct {
	Key        Key
	Fields     map[string]*flashlightv1.Value
	UpdateTime time.Time
	CreateTime time.Time
}

func fromProtoDocument(msg *flashlightv1.Document) (Document, error) {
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
	return Document{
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
	EqualPrefix []*flashlightv1.Scalar
	NextRange   *flashlightv1.Range
	PageSize    uint32
	PageToken   string
	Mask        DocumentMask
}

func (query Query) toProto() *flashlightv1.QueryRequest {
	return &flashlightv1.QueryRequest{
		Collection:  string(query.Collection),
		Index:       string(query.Index),
		EqualPrefix: query.EqualPrefix,
		NextRange:   query.NextRange,
		PageSize:    query.PageSize,
		PageToken:   query.PageToken,
		Mask:        query.Mask.toOptionalProto(),
	}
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

func fromProtoBatchGetResult(msg *flashlightv1.BatchGetResult) (BatchGetResult, error) {
	switch result := msg.GetResult().(type) {
	case *flashlightv1.BatchGetResult_Found:
		doc, err := fromProtoDocument(result.Found)
		if err != nil {
			return BatchGetResult{}, err
		}
		return BatchGetResult{Key: doc.Key, Document: &doc}, nil
	case *flashlightv1.BatchGetResult_Missing:
		if result.Missing != nil {
			return BatchGetResult{Key: fromProtoKey(result.Missing)}, nil
		}
	}
	return BatchGetResult{}, errors.New("server returned an empty batch get result")
}

func fromProtoPage(messages []*flashlightv1.Document, nextPageToken string) (Page, error) {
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
	message flashlightv1.Precondition
}

// Exists requires the document to exist or be absent, according to exists.
func Exists(exists bool) *Precondition {
	return &Precondition{message: flashlightv1.Precondition{
		ConditionType: &flashlightv1.Precondition_Exists{Exists: exists},
	}}
}

// UpdatedAt requires an existing document with the given update time.
func UpdatedAt(updateTime time.Time) *Precondition {
	return &Precondition{message: flashlightv1.Precondition{
		ConditionType: &flashlightv1.Precondition_UpdateTime{UpdateTime: timestamppb.New(updateTime)},
	}}
}

func (condition *Precondition) toProto() *flashlightv1.Precondition {
	if condition == nil {
		return nil
	}
	return &condition.message
}

// Operation is a condition or mutation that Apply executes as part of a batch.
type Operation struct {
	message *flashlightv1.Operation
}

// PutOperation creates a full replacement or insertion from a JSON object.
// A nil condition permits either.
func PutOperation(key Key, bodyJSON string, condition *Precondition) (Operation, error) {
	return jsonWriteOperation(key, bodyJSON, nil, condition)
}

// PatchOperation applies the fields selected by mask from a JSON object.
// A selected field missing from the object is deleted.
func PatchOperation(key Key, bodyJSON string, mask DocumentMask, condition *Precondition) (Operation, error) {
	return jsonWriteOperation(key, bodyJSON, mask.toProto(), condition)
}

// TypedPutOperation creates a full replacement or insertion with explicit
// Protobuf types, including calendar dates and timestamps.
func TypedPutOperation(key Key, body *flashlightv1.MapValue, condition *Precondition) Operation {
	return putOperation(key, body, nil, condition)
}

// TypedPatchOperation applies the fields selected by mask with explicit Protobuf types.
func TypedPatchOperation(key Key, body *flashlightv1.MapValue, mask DocumentMask, condition *Precondition) Operation {
	return putOperation(key, body, mask.toProto(), condition)
}

func jsonWriteOperation(key Key, bodyJSON string, mask *flashlightv1.DocumentMask, condition *Precondition) (Operation, error) {
	body, err := flashlightv1.ParseJSONObject([]byte(bodyJSON))
	if err != nil {
		return Operation{}, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("parse document JSON: %w", err))
	}
	return putOperation(key, body, mask, condition), nil
}

func putOperation(key Key, body *flashlightv1.MapValue, mask *flashlightv1.DocumentMask, condition *Precondition) Operation {
	return Operation{message: &flashlightv1.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
			Body:       body,
			UpdateMask: mask,
		}},
	}}
}

// DeleteOperation creates a conditional deletion in a batch.
func DeleteOperation(key Key, condition *Precondition) Operation {
	return Operation{message: &flashlightv1.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change:          &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{}},
	}}
}

// CheckOperation guards the state of a document without changing it.
// The condition is required.
func CheckOperation(key Key, condition *Precondition) Operation {
	return Operation{message: &flashlightv1.Operation{
		Key:             key.toProto(),
		CurrentDocument: condition.toProto(),
		Change:          &flashlightv1.Operation_Check{Check: &flashlightv1.Check{}},
	}}
}
