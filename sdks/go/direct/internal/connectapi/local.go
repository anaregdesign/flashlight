package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go"
	"google.golang.org/protobuf/proto"
)

// Bind shares the authenticated service implementation with the RPC handler.
// start admits each call and links it to the runtime lifetime.
func Bind(services Registry, start func(context.Context) (context.Context, func(), error)) sdk.Backend {
	return &local{api: handler{services: services}, start: start}
}

type local struct {
	api   handler
	start func(context.Context) (context.Context, func(), error)
}

func (*local) ServiceError(err error) bool {
	var status *connect.Error
	return errors.As(err, &status)
}

func validate(req connect.AnyRequest) error {
	if proto.Size(req.Any().(proto.Message)) > MaxMessageBytes {
		return connect.NewError(connect.CodeResourceExhausted, errors.New("request exceeds message limit"))
	}
	return nil
}

func call[A, B any](ctx context.Context, l *local, req *connect.Request[A], fn func(context.Context, *connect.Request[A]) (*connect.Response[B], error)) (*connect.Response[B], error) {
	ctx, finish, err := l.start(ctx)
	if err != nil {
		return nil, err
	}
	defer finish()
	if err := validate(req); err != nil {
		return nil, err
	}
	return fn(ctx, req)
}

func (l *local) Get(ctx context.Context, req *connect.Request[pb.GetRequest]) (*connect.Response[pb.GetResponse], error) {
	return call(ctx, l, req, l.api.Get)
}

func (l *local) BatchGet(ctx context.Context, req *connect.Request[pb.BatchGetRequest]) (*connect.Response[pb.BatchGetResponse], error) {
	response, err := call(ctx, l, req, l.api.BatchGet)
	if err != nil {
		return nil, err
	}
	// A Remote decode gives each slot independent ownership. Preserve that
	// behavior even when the store deduplicates repeated keys in this process.
	seen := make(map[*pb.BatchGetResult]bool)
	for i, entry := range response.Msg.Results {
		if seen[entry] {
			response.Msg.Results[i] = proto.CloneOf(entry)
		}
		seen[entry] = true
	}
	return response, nil
}

func (l *local) List(ctx context.Context, req *connect.Request[pb.ListRequest]) (*connect.Response[pb.ListResponse], error) {
	return call(ctx, l, req, l.api.List)
}

func (l *local) Query(ctx context.Context, req *connect.Request[pb.QueryRequest]) (*connect.Response[pb.QueryResponse], error) {
	return call(ctx, l, req, l.api.Query)
}

func (l *local) Count(ctx context.Context, req *connect.Request[pb.CountRequest]) (*connect.Response[pb.CountResponse], error) {
	return call(ctx, l, req, l.api.Count)
}

func (l *local) Apply(ctx context.Context, req *connect.Request[pb.ApplyRequest]) (*connect.Response[pb.ApplyResponse], error) {
	return call(ctx, l, req, l.api.Apply)
}

func (l *local) AckChanges(ctx context.Context, req *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	return call(ctx, l, req, l.api.AckChanges)
}

// The producer hands off a single frame at a time. Closing the stream
// interrupts a blocked send and cancels the underlying Hitch subscription.
type frames struct {
	cancel  context.CancelFunc
	next    chan *pb.WatchChangesResponse
	current *pb.WatchChangesResponse
	err     error
}

func (f *frames) Receive() bool {
	msg, ok := <-f.next
	f.current = msg
	return ok
}
func (f *frames) Msg() *pb.WatchChangesResponse { return f.current }
func (f *frames) Err() error                    { return f.err }
func (f *frames) Close() error                  { f.cancel(); return nil }

func (l *local) WatchChanges(ctx context.Context, req *connect.Request[pb.WatchChangesRequest]) (sdk.FrameStream, error) {
	if err := validate(req); err != nil {
		return nil, err
	}
	ctx, finish, err := l.start(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	f := &frames{cancel: cancel, next: make(chan *pb.WatchChangesResponse)}
	go func() {
		defer finish()
		defer cancel()
		defer close(f.next)
		f.err = l.api.watch(ctx, req, func(out *pb.WatchChangesResponse) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case f.next <- out:
				return nil
			}
		})
	}()
	return f, nil
}
