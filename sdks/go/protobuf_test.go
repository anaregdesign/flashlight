package sdk_test

import (
	"context"
	"testing"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Method expressions and composite types require identity with existing callers' types.
var (
	_ func(sdk.Key, *pb.MapValue, *sdk.Precondition) sdk.Operation                                   = sdk.TypedPutOperation
	_ func(sdk.Key, *pb.MapValue, sdk.DocumentMask, *sdk.Precondition) (sdk.Operation, error)        = sdk.TypedPatchOperation
	_ func(*sdk.Namespace, context.Context, sdk.Collection, sdk.Index, []*pb.Scalar) (uint64, error) = (*sdk.Namespace).Count

	_ map[string]*pb.Value     = sdk.Document{}.Fields
	_ []*pb.Scalar             = sdk.Query{}.EqualPrefix
	_ *pb.Range                = sdk.Query{}.NextRange
	_ *pb.CommitOutcomeUnknown = (*sdk.CommitOutcomeUnknown)(nil)
)

func TestProtobufVariants(t *testing.T) {
	// Each generated oneof accepts only its own concrete variants. Check the
	// alias list against the descriptors when the Protobuf dependency changes.
	values := []*pb.Value{
		{Kind: &sdk.Value_NullValue{NullValue: sdk.NullValue_NULL_VALUE_NULL}},
		{Kind: &sdk.Value_BooleanValue{}},
		{Kind: &sdk.Value_StringValue{}},
		{Kind: &sdk.Value_IntegerValue{}},
		{Kind: &sdk.Value_UnsignedIntegerValue{}},
		{Kind: &sdk.Value_DoubleValue{}},
		{Kind: &sdk.Value_DecimalValue{}},
		{Kind: &sdk.Value_MapValue{MapValue: &sdk.MapValue{}}},
		{Kind: &sdk.Value_ArrayValue{ArrayValue: &sdk.ArrayValue{}}},
		{Kind: &sdk.Value_DateValue{DateValue: &sdk.Date{}}},
		{Kind: &sdk.Value_TimestampValue{TimestampValue: &sdk.Timestamp{}}},
	}
	scalars := []*pb.Scalar{
		{Value: &sdk.Scalar_StringValue{}},
		{Value: &sdk.Scalar_IntegerValue{}},
		{Value: &sdk.Scalar_BooleanValue{}},
		{Value: &sdk.Scalar_UnsignedIntegerValue{}},
		{Value: &sdk.Scalar_DoubleValue{}},
		{Value: &sdk.Scalar_DecimalValue{}},
		{Value: &sdk.Scalar_DateValue{DateValue: &sdk.Date{}}},
		{Value: &sdk.Scalar_TimestampValue{TimestampValue: &sdk.Timestamp{}}},
		{Value: &sdk.Scalar_NullValue{NullValue: sdk.NullValue_NULL_VALUE_NULL}},
	}
	checkVariants(t, "kind", values)
	checkVariants(t, "value", scalars)
	if sdk.NullValue_NULL_VALUE_UNSPECIFIED != pb.NullValue_NULL_VALUE_UNSPECIFIED ||
		sdk.NullValue_NULL_VALUE_NULL != pb.NullValue_NULL_VALUE_NULL {
		t.Fatal("SDK null constants differ from Protobuf")
	}
}

func checkVariants[T protoreflect.ProtoMessage](t *testing.T, name protoreflect.Name, messages []T) {
	t.Helper()
	oneof := messages[0].ProtoReflect().Descriptor().Oneofs().ByName(name)
	seen := make(map[protoreflect.FieldNumber]bool)
	for _, msg := range messages {
		field := msg.ProtoReflect().WhichOneof(oneof)
		if field == nil {
			t.Fatalf("missing %s variant", oneof.FullName())
		}
		seen[field.Number()] = true
	}
	if want := oneof.Fields().Len(); len(seen) != want {
		t.Errorf("%s covers %d variants, want %d", oneof.FullName(), len(seen), want)
	}
}
