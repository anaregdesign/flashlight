package connectapi_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestTypedDateAndTimestampQuery(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	if err := store.CreateIndex(ctx, document.IndexDefinition{
		Collection: "events",
		Name:       "schedule",
		Fields: []document.IndexField{
			{Path: []string{"schedule", "date"}, Type: document.DateField},
			{Path: []string{"schedule", "time"}, Type: document.TimestampField},
		},
	}); err != nil {
		t.Fatal(err)
	}

	eventDate := &date.Date{Year: 2024, Month: 2, Day: 29}
	start := time.Date(2024, 2, 29, 12, 0, 0, 500, time.UTC)
	lower := timestamppb.New(start)
	upper := timestamppb.New(start.Add(time.Nanosecond))
	for _, test := range []struct {
		name        string
		wireOptions []connect.ClientOption
	}{
		{name: "binary"},
		{name: "ProtoJSON", wireOptions: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := testClient(store, test.wireOptions...)
			initEvent := func(suffix string, date *pb.Value, instant *timestamppb.Timestamp) *pb.Operation {
				key := &pb.DocumentKey{Collection: "events", Id: test.name + "-" + suffix}
				op := putIfAbsent(key, "{}")
				op.GetPut().Body.Fields = map[string]*pb.Value{
					"schedule": {Kind: &pb.Value_MapValue{MapValue: &pb.MapValue{Fields: map[string]*pb.Value{
						"date": date,
						"time": {Kind: &pb.Value_TimestampValue{TimestampValue: instant}},
					}}}},
				}
				return op
			}
			dateValue := &pb.Value{Kind: &pb.Value_DateValue{DateValue: eventDate}}
			first := initEvent("first", dateValue, lower)
			updateTimes := apply(t, client, first, initEvent("upper", dateValue, upper),
				initEvent("string", &pb.Value{Kind: &pb.Value_StringValue{StringValue: "2024-02-29"}}, lower))
			query := &pb.QueryRequest{
				Collection:  "events",
				Index:       "schedule",
				EqualPrefix: []*pb.Scalar{{Value: &pb.Scalar_DateValue{DateValue: eventDate}}},
				NextRange: &pb.Range{
					Lower: &pb.Scalar{Value: &pb.Scalar_TimestampValue{TimestampValue: lower}},
					Upper: &pb.Scalar{Value: &pb.Scalar_TimestampValue{TimestampValue: upper}},
				},
			}
			for _, want := range []int{1, 0} {
				page := readQuery(t, client, query)
				if len(page.GetDocuments()) != want {
					t.Fatalf("Query returned %d documents, want %d", len(page.GetDocuments()), want)
				}
				if want == 0 {
					break
				}
				got := page.GetDocuments()[0]
				schedule := got.GetFields()["schedule"].GetMapValue().GetFields()
				if got.GetKey().GetId() != first.GetKey().GetId() ||
					!proto.Equal(schedule["date"].GetDateValue(), eventDate) ||
					!proto.Equal(schedule["time"].GetTimestampValue(), lower) {
					t.Fatalf("Query returned the wrong event: %v", got)
				}
				apply(t, client, deleteOperation(first.GetKey(), updateTimes[0]))
			}
			query.EqualPrefix = []*pb.Scalar{{Value: &pb.Scalar_StringValue{StringValue: "2024-02-29"}}}
			_, err := client.Query(ctx, connect.NewRequest(query))
			requireCode(t, err, connect.CodeInvalidArgument)
			query.EqualPrefix = []*pb.Scalar{{Value: &pb.Scalar_DateValue{DateValue: &date.Date{Month: 2, Day: 29}}}}
			_, err = client.Query(ctx, connect.NewRequest(query))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
}
