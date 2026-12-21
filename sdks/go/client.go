package sdk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/internal/shape"
)

// Client calls the Flashlight document API through one explicit backend.
type Client struct {
	documents Backend
}

// Backend supplies the DocumentService operations to the SDK. The Direct
// module implements this interface without an HTTP client or listener.
type Backend interface {
	// ServiceError distinguishes an explicit service verdict from a transport failure.
	ServiceError(error) bool
	Get(context.Context, *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error)
	BatchGet(context.Context, *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error)
	List(context.Context, *connect.Request[pb.ListRequest]) (*connect.Response[pb.ListResponse], error)
	Query(context.Context, *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error)
	Apply(context.Context, *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error)
	Count(context.Context, *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error)
	// Server stream for one authenticated Group and partition. Empty frames
	// signal readiness or liveness. AckChanges confirms matching events.
	// A Group filter can skip nonmatching offsets between deliveries.
	WatchChanges(context.Context, *connect.Request[pb.WatchChangesRequest]) (FrameStream, error)
	AckChanges(context.Context, *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error)
}

// FrameStream is single-reader. Canceling its opening context interrupts Receive.
type FrameStream interface {
	Receive() bool
	Msg() *pb.WatchChangesResponse
	Err() error
	Close() error
}

// NewClientWithBackend binds a backend. Applications normally use NewClient
// for Remote or the Direct module's Runtime.NewClient.
func NewClientWithBackend(b Backend) *Client { return &Client{documents: b} }

type remote struct {
	pbconnect.DocumentServiceClient
}

func (remote) ServiceError(err error) bool { return connect.IsWireError(err) }

func (c remote) WatchChanges(ctx context.Context, req *connect.Request[pb.WatchChangesRequest]) (FrameStream, error) {
	stream, err := c.DocumentServiceClient.WatchChanges(ctx, req)
	if err != nil {
		return nil, err
	}
	return stream, nil
}

// Namespace scopes every operation to one named namespace.
type Namespace struct {
	documents Backend
	name      string
}

// Namespace returns a local handle sharing the client's transport.
func (c *Client) Namespace(name string) *Namespace {
	return &Namespace{documents: c.documents, name: name}
}

// NewClient connects to a Flashlight server at baseURL.
func NewClient(httpClient connect.HTTPClient, baseURL string, options ...connect.ClientOption) *Client {
	return NewClientWithBackend(remote{pbconnect.NewDocumentServiceClient(httpClient, baseURL, options...)})
}

// Get reads one document and its timestamps, optionally projecting its fields.
func (c *Namespace) Get(ctx context.Context, key Key, masks ...DocumentMask) (Document, error) {
	mask, err := readMask(masks)
	if err != nil {
		return Document{}, err
	}
	response, err := c.documents.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: c.name, Key: key.toProto(), Mask: mask}))
	if err != nil {
		return Document{}, err
	}
	return fromProtoDocument(response.Msg.GetDocument())
}

// BatchGet reads documents in request order, with no common snapshot across
// all results. Missing keys have a nil Document. A mask applies to all results.
func (c *Namespace) BatchGet(ctx context.Context, keys []Key, masks ...DocumentMask) ([]BatchGetResult, error) {
	mask, err := readMask(masks)
	if err != nil {
		return nil, err
	}
	request := &pb.BatchGetRequest{Namespace: c.name, Keys: make([]*pb.DocumentKey, len(keys)), Mask: mask}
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

// List returns a page of documents in ID order. Follow NextPageToken even on
// empty pages caused by deletion markers. Each page is read independently.
// Zero uses the default page size.
// An optional mask applies to every document in the page.
func (c *Namespace) List(ctx context.Context, collection Collection, pageSize uint32, pageToken string, masks ...DocumentMask) (Page, error) {
	mask, err := readMask(masks)
	if err != nil {
		return Page{}, err
	}
	response, err := c.documents.List(ctx, connect.NewRequest(&pb.ListRequest{Namespace: c.name,
		Collection: string(collection), PageSize: pageSize, PageToken: pageToken, Mask: mask,
	}))
	if err != nil {
		return Page{}, err
	}
	return fromProtoPage(response.Msg.GetDocuments(), response.Msg.GetNextPageToken())
}

func readMask(masks []DocumentMask) (*pb.DocumentMask, error) {
	switch len(masks) {
	case 0:
		return nil, nil
	case 1:
		return masks[0].toOptionalProto()
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a read accepts at most one document mask"))
	}
}

// Query reads one page of documents matching the named index predicate.
// Follow NextPageToken even on short pages; successive pages do not share a snapshot.
func (c *Namespace) Query(ctx context.Context, query Query) (Page, error) {
	if err := shape.Scalars(query.EqualPrefix, query.NextRange); err != nil {
		return Page{}, err
	}
	request, err := query.toProto()
	if err != nil {
		return Page{}, err
	}
	request.Namespace = c.name
	response, err := c.documents.Query(ctx, connect.NewRequest(request))
	if err != nil {
		return Page{}, err
	}
	return fromProtoPage(response.Msg.GetDocuments(), response.Msg.GetNextPageToken())
}

// Count reads an eventually consistent materialized count. Supply every
// scalar of the asynchronous index tuple in the declared order and type.
func (c *Namespace) Count(ctx context.Context, collection Collection, index Index, tuple []*Scalar) (uint64, error) {
	if err := shape.Scalars(tuple, nil); err != nil {
		return 0, err
	}
	res, err := c.documents.Count(ctx, connect.NewRequest(&pb.CountRequest{Namespace: c.name,
		Collection: string(collection), Index: string(index), Tuple: tuple,
	}))
	if err != nil {
		return 0, err
	}
	return res.Msg.Count, nil
}

// Apply evaluates all operations against the same committed state and applies
// their mutations atomically. A CheckOperation guards a document's state
// without changing it. Apply returns one shared update time for all Put
// operations in the batch, or nil when the batch contains no Put.
func (c *Namespace) Apply(ctx context.Context, operations ...Operation) (*time.Time, error) {
	request := &pb.ApplyRequest{Namespace: c.name, Batch: make([]*pb.Operation, len(operations))}
	hasPut := false
	for i, operation := range operations {
		if operation.message == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d is unset", i))
		}
		condition := operation.message.GetCurrentDocument()
		switch change := operation.message.GetChange().(type) {
		case *pb.Operation_Put:
			if change.Put.GetBody() == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("put operation %d has no body", i))
			}
			if err := shape.Body(change.Put.GetBody()); err != nil {
				return nil, err
			}
			hasPut = true
		case *pb.Operation_Delete:
		case *pb.Operation_Check:
			if condition == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("check operation %d has no precondition", i))
			}
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d has no change", i))
		}
		if err := validatePrecondition(condition); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation %d has an invalid precondition: %w", i, err))
		}
		request.Batch[i] = operation.message
	}
	response, err := c.documents.Apply(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	raw := response.Msg.GetUpdateTime()
	if !hasPut {
		if raw != nil {
			return nil, errors.New("apply returned an update time for a batch without puts")
		}
		return nil, nil
	}
	updated, err := parseMicrosecondTime(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid update time returned by apply: %w", err)
	}
	return &updated, nil
}

func validatePrecondition(condition *pb.Precondition) error {
	if condition == nil {
		return nil
	}
	switch value := condition.GetConditionType().(type) {
	case *pb.Precondition_Exists:
		return nil
	case *pb.Precondition_UpdateTime:
		_, err := parseMicrosecondTime(value.UpdateTime)
		return err
	default:
		return errors.New("precondition type is unset")
	}
}

// Put inserts or replaces a document from a JSON object and returns its new
// update time. A nil condition permits either an insertion or a replacement.
func (c *Namespace) Put(ctx context.Context, key Key, bodyJSON string, condition *Precondition) (time.Time, error) {
	operation, err := PutOperation(key, bodyJSON, condition)
	if err != nil {
		return time.Time{}, err
	}
	return c.applyPut(ctx, operation)
}

// Patch writes the fields selected by mask from a JSON object and
// returns the new update time. A selected field missing from the object is deleted.
// A nested assignment creates maps along the selected path, replacing any
// scalar or array ancestors.
// A nil or empty mask selects zero fields and still updates the timestamp.
func (c *Namespace) Patch(ctx context.Context, key Key, bodyJSON string, mask DocumentMask, condition *Precondition) (time.Time, error) {
	operation, err := PatchOperation(key, bodyJSON, mask, condition)
	if err != nil {
		return time.Time{}, err
	}
	return c.applyPut(ctx, operation)
}

func (c *Namespace) applyPut(ctx context.Context, operation Operation) (time.Time, error) {
	updated, err := c.Apply(ctx, operation)
	if err != nil {
		return time.Time{}, err
	}
	return *updated, nil
}

// Delete removes one document. A nil precondition permits unconditional deletion.
func (c *Namespace) Delete(ctx context.Context, key Key, condition *Precondition) error {
	_, err := c.Apply(ctx, DeleteOperation(key, condition))
	return err
}
