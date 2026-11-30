package sdk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

// Client calls the Flashlight document API over Connect.
type Client struct {
	documents flashlightv1connect.DocumentServiceClient
}

// NewClient connects to a Flashlight server at baseURL.
func NewClient(httpClient connect.HTTPClient, baseURL string, options ...connect.ClientOption) *Client {
	return &Client{documents: flashlightv1connect.NewDocumentServiceClient(httpClient, baseURL, options...)}
}

// Get reads one document and its timestamps, optionally projecting its fields.
func (c *Client) Get(ctx context.Context, key Key, masks ...DocumentMask) (Document, error) {
	mask, err := readMask(masks)
	if err != nil {
		return Document{}, err
	}
	response, err := c.documents.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: key.toProto(), Mask: mask}))
	if err != nil {
		return Document{}, err
	}
	return fromProtoDocument(response.Msg.GetDocument())
}

// BatchGet reads documents from one snapshot in request order. Missing keys
// have a result with a nil Document. An optional mask applies to all results.
func (c *Client) BatchGet(ctx context.Context, keys []Key, masks ...DocumentMask) ([]BatchGetResult, error) {
	mask, err := readMask(masks)
	if err != nil {
		return nil, err
	}
	request := &flashlightv1.BatchGetRequest{Keys: make([]*flashlightv1.DocumentKey, len(keys)), Mask: mask}
	for i, key := range keys {
		request.Keys[i] = key.toProto()
	}
	response, err := c.documents.BatchGet(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	wireResults := response.Msg.GetResults()
	if len(wireResults) != len(keys) {
		return nil, fmt.Errorf("batch get returned %d results for %d keys", len(wireResults), len(keys))
	}
	results := make([]BatchGetResult, len(keys))
	for i, wire := range wireResults {
		result, err := fromProtoBatchGetResult(wire)
		if err != nil {
			return nil, fmt.Errorf("batch get result %d: %w", i, err)
		}
		if result.Key != keys[i] {
			return nil, fmt.Errorf("batch get result %d did not match the requested key", i)
		}
		results[i] = result
	}
	return results, nil
}

// List returns a page of documents in ID order. A zero page size uses the server default.
// An optional mask applies to every document in the page.
func (c *Client) List(ctx context.Context, collection Collection, pageSize uint32, pageToken string, masks ...DocumentMask) (Page, error) {
	mask, err := readMask(masks)
	if err != nil {
		return Page{}, err
	}
	response, err := c.documents.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{
		Collection: string(collection), PageSize: pageSize, PageToken: pageToken, Mask: mask,
	}))
	if err != nil {
		return Page{}, err
	}
	return fromProtoPage(response.Msg.GetDocuments(), response.Msg.GetNextPageToken())
}

func readMask(masks []DocumentMask) (*flashlightv1.DocumentMask, error) {
	switch len(masks) {
	case 0:
		return nil, nil
	case 1:
		return masks[0].toProto(), nil
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a read accepts at most one document mask"))
	}
}

// Query reads one page of documents matching the named index predicate.
func (c *Client) Query(ctx context.Context, query Query) (Page, error) {
	response, err := c.documents.Query(ctx, connect.NewRequest(query.toProto()))
	if err != nil {
		return Page{}, err
	}
	return fromProtoPage(response.Msg.GetDocuments(), response.Msg.GetNextPageToken())
}

// Apply evaluates all operations against the same committed state and applies
// their mutations atomically. A CheckOperation guards a document's state
// without changing it. Only Put operations return new update times, in
// request order.
func (c *Client) Apply(ctx context.Context, operations ...Operation) ([]time.Time, error) {
	request := &flashlightv1.ApplyRequest{Operations: make([]*flashlightv1.Operation, len(operations))}
	putCount := 0
	for i, operation := range operations {
		if operation.message == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d is unset", i))
		}
		var condition *flashlightv1.Precondition
		switch change := operation.message.GetChange().(type) {
		case *flashlightv1.Operation_Put:
			if change.Put.GetBody() == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("put operation %d has no body", i))
			}
			condition = change.Put.GetCurrentDocument()
			putCount++
		case *flashlightv1.Operation_Delete:
			condition = change.Delete.GetCurrentDocument()
		case *flashlightv1.Operation_Check:
			condition = change.Check.GetCurrentDocument()
			if condition == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("check operation %d has no precondition", i))
			}
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d has no change", i))
		}
		if err := validatePrecondition(condition); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d has an invalid precondition: %w", i, err))
		}
		request.Operations[i] = operation.message
	}
	response, err := c.documents.Apply(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	raw := response.Msg.GetUpdateTimes()
	if len(raw) != putCount {
		return nil, fmt.Errorf("apply returned %d update times for %d puts", len(raw), putCount)
	}
	updated := make([]time.Time, len(raw))
	for i, value := range raw {
		at, err := parseMicrosecondTime(value)
		if err != nil {
			return nil, fmt.Errorf("invalid update time %d returned by apply: %w", i, err)
		}
		updated[i] = at
	}
	return updated, nil
}

func validatePrecondition(condition *flashlightv1.Precondition) error {
	if condition == nil {
		return nil
	}
	switch value := condition.GetConditionType().(type) {
	case *flashlightv1.Precondition_Exists:
		return nil
	case *flashlightv1.Precondition_UpdateTime:
		_, err := parseMicrosecondTime(value.UpdateTime)
		return err
	default:
		return errors.New("precondition type is unset")
	}
}

// Put inserts or replaces a document from a JSON object and returns its new
// update time. A nil condition permits either an insertion or a replacement.
func (c *Client) Put(ctx context.Context, key Key, bodyJSON string, condition *Precondition) (time.Time, error) {
	operation, err := PutOperation(key, bodyJSON, condition)
	if err != nil {
		return time.Time{}, err
	}
	return c.applyPut(ctx, operation)
}

// Patch writes only the fields selected by mask from a JSON object and
// returns the new update time. A selected field missing from the object is deleted.
func (c *Client) Patch(ctx context.Context, key Key, bodyJSON string, mask DocumentMask, condition *Precondition) (time.Time, error) {
	operation, err := PatchOperation(key, bodyJSON, mask, condition)
	if err != nil {
		return time.Time{}, err
	}
	return c.applyPut(ctx, operation)
}

func (c *Client) applyPut(ctx context.Context, operation Operation) (time.Time, error) {
	updated, err := c.Apply(ctx, operation)
	if err != nil {
		return time.Time{}, err
	}
	return updated[0], nil
}

// Delete removes one document. A nil precondition permits unconditional deletion.
func (c *Client) Delete(ctx context.Context, key Key, condition *Precondition) error {
	_, err := c.Apply(ctx, DeleteOperation(key, condition))
	return err
}
