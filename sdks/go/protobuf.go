package sdk

import (
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Value is a document field. Set Kind to one of the generated Value_* variants.
// MapValue and ArrayValue can contain nested values.
type (
	Value      = pb.Value
	MapValue   = pb.MapValue
	ArrayValue = pb.ArrayValue

	Value_NullValue            = pb.Value_NullValue
	Value_BooleanValue         = pb.Value_BooleanValue
	Value_StringValue          = pb.Value_StringValue
	Value_IntegerValue         = pb.Value_IntegerValue
	Value_UnsignedIntegerValue = pb.Value_UnsignedIntegerValue
	Value_DoubleValue          = pb.Value_DoubleValue
	Value_DecimalValue         = pb.Value_DecimalValue
	Value_MapValue             = pb.Value_MapValue
	Value_ArrayValue           = pb.Value_ArrayValue
	Value_DateValue            = pb.Value_DateValue
	Value_TimestampValue       = pb.Value_TimestampValue
)

// Scalar is an index component for [Query] and [Namespace.Count]. Set Value
// to a Scalar_* variant matching the declared index field type.
type (
	Scalar = pb.Scalar

	Scalar_StringValue          = pb.Scalar_StringValue
	Scalar_IntegerValue         = pb.Scalar_IntegerValue
	Scalar_BooleanValue         = pb.Scalar_BooleanValue
	Scalar_UnsignedIntegerValue = pb.Scalar_UnsignedIntegerValue
	Scalar_DoubleValue          = pb.Scalar_DoubleValue
	Scalar_DecimalValue         = pb.Scalar_DecimalValue
	Scalar_DateValue            = pb.Scalar_DateValue
	Scalar_TimestampValue       = pb.Scalar_TimestampValue
	Scalar_NullValue            = pb.Scalar_NullValue
)

// Range includes its lower bound and excludes its upper bound.
type Range = pb.Range

// Date is a Gregorian calendar date with a year, month and day.
type Date = date.Date

// Timestamp is a Protobuf instant used in document fields and index components.
type Timestamp = timestamppb.Timestamp

// NullValue represents an explicit null in a [Value] or [Scalar].
// Use [NullValue_NULL_VALUE_NULL] for a stored null.
type NullValue = pb.NullValue

const (
	NullValue_NULL_VALUE_UNSPECIFIED = pb.NullValue_NULL_VALUE_UNSPECIFIED
	NullValue_NULL_VALUE_NULL        = pb.NullValue_NULL_VALUE_NULL
)

// CommitOutcomeUnknown is a Connect error detail indicating that an Apply
// may have committed. Reconcile the outcome before resubmitting the write.
type CommitOutcomeUnknown = pb.CommitOutcomeUnknown
