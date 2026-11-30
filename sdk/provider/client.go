package provider

import (
	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

// NewDocumentClient constructs the document transport for the SDK.
func NewDocumentClient(httpClient connect.HTTPClient, baseURL string, options ...connect.ClientOption) flashlightv1connect.DocumentServiceClient {
	return flashlightv1connect.NewDocumentServiceClient(httpClient, baseURL, options...)
}
