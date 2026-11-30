package sdk

import (
	"context"
	"fmt"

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

// Get reads one document and its current revision.
func (c *Client) Get(ctx context.Context, collection, id string) (*flashlightv1.Document, error) {
	response, err := c.documents.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{
		Key: &flashlightv1.DocumentKey{Collection: collection, Id: id},
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg.GetDocument(), nil
}

// List returns a page of documents in ID order. A zero page size uses the server default.
func (c *Client) List(ctx context.Context, collection string, pageSize uint32, pageToken string) (*flashlightv1.ListResponse, error) {
	response, err := c.documents.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{
		Collection: collection, PageSize: pageSize, PageToken: pageToken,
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// Query reads one page of documents matching the named index predicate.
func (c *Client) Query(ctx context.Context, request *flashlightv1.QueryRequest) (*flashlightv1.QueryResponse, error) {
	response, err := c.documents.Query(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// Apply evaluates all operations against the same committed state and applies
// their mutations atomically. A CheckRevision operation guards an existing
// document without changing it. Only Put operations return fresh revisions,
// in request order.
func (c *Client) Apply(ctx context.Context, operations ...*flashlightv1.Operation) (*flashlightv1.ApplyResponse, error) {
	response, err := c.documents.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: operations}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// Put applies one conditional Put and returns the document's new revision.
func (c *Client) Put(ctx context.Context, collection, id string, put *flashlightv1.Put) ([]byte, error) {
	response, err := c.Apply(ctx, &flashlightv1.Operation{
		Key:    &flashlightv1.DocumentKey{Collection: collection, Id: id},
		Change: &flashlightv1.Operation_Put{Put: put},
	})
	if err != nil {
		return nil, err
	}
	revisions := response.GetRevisions()
	if len(revisions) != 1 {
		return nil, fmt.Errorf("apply returned %d revisions for one Put", len(revisions))
	}
	return revisions[0], nil
}

// Delete removes one document when its revision matches expectedRevision.
func (c *Client) Delete(ctx context.Context, collection, id string, expectedRevision []byte) error {
	_, err := c.Apply(ctx, &flashlightv1.Operation{
		Key: &flashlightv1.DocumentKey{Collection: collection, Id: id},
		Change: &flashlightv1.Operation_Delete{
			Delete: &flashlightv1.Delete{ExpectedRevision: expectedRevision},
		},
	})
	return err
}
