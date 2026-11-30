package sdk

import (
	"context"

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

// Write atomically applies the supplied conditional operations.
func (c *Client) Write(ctx context.Context, operations ...*flashlightv1.WriteOperation) (*flashlightv1.WriteResponse, error) {
	response, err := c.documents.Write(ctx, connect.NewRequest(&flashlightv1.WriteRequest{Operations: operations}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}
