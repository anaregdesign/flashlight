package document

import (
	"math"
	"unicode/utf8"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/proto"
)

// ValidateBody checks the types, depth, and encoded size of a document body.
func ValidateBody(body *pb.MapValue) error {
	if err := validateObject(body, 1); err != nil {
		return err
	}
	if proto.Size(body) > MaxBodyBytes {
		return ErrResourceLimit
	}
	return nil
}

func validateObject(body *pb.MapValue, depth int) error {
	if body == nil {
		return ErrInvalidArgument
	}
	if depth > MaxValueDepth {
		return ErrResourceLimit
	}
	for name, value := range body.GetFields() {
		if !utf8.ValidString(name) {
			return ErrInvalidArgument
		}
		if err := validateValue(value, depth); err != nil {
			return err
		}
	}
	return nil
}

func validateValue(value *pb.Value, depth int) error {
	switch kind := value.GetKind().(type) {
	case *pb.Value_NullValue:
		if kind.NullValue != pb.NullValue_NULL_VALUE_NULL {
			return ErrInvalidArgument
		}
	case *pb.Value_BooleanValue, *pb.Value_IntegerValue, *pb.Value_UnsignedIntegerValue:
	case *pb.Value_StringValue:
		if !utf8.ValidString(kind.StringValue) {
			return ErrInvalidArgument
		}
	case *pb.Value_DoubleValue:
		if math.IsNaN(kind.DoubleValue) || math.IsInf(kind.DoubleValue, 0) {
			return ErrInvalidArgument
		}
	case *pb.Value_DecimalValue:
		return ValidateDecimal(kind.DecimalValue)
	case *pb.Value_DateValue:
		if kind.DateValue == nil {
			return ErrInvalidArgument
		}
		return (Date{Year: kind.DateValue.GetYear(), Month: kind.DateValue.GetMonth(), Day: kind.DateValue.GetDay()}).Validate()
	case *pb.Value_TimestampValue:
		if kind.TimestampValue.CheckValid() != nil {
			return ErrInvalidArgument
		}
	case *pb.Value_MapValue:
		return validateObject(kind.MapValue, depth+1)
	case *pb.Value_ArrayValue:
		if kind.ArrayValue == nil {
			return ErrInvalidArgument
		}
		if depth >= MaxValueDepth {
			return ErrResourceLimit
		}
		for _, element := range kind.ArrayValue.GetValues() {
			if err := validateValue(element, depth+1); err != nil {
				return err
			}
		}
	default:
		return ErrInvalidArgument
	}
	return nil
}

// IndexFieldValue follows object members and returns a matching scalar.
func IndexFieldValue(body *pb.MapValue, field IndexField) (Scalar, bool) {
	if len(field.Path) == 0 {
		return Scalar{}, false
	}
	for _, segment := range field.Path[:len(field.Path)-1] {
		body = body.GetFields()[segment].GetMapValue()
	}
	value, ok := ScalarValue(body.GetFields()[field.Path[len(field.Path)-1]])
	return value, ok && value.Type == field.Type
}

// ScalarValue converts a scalar Document value to an index operand.
func ScalarValue(value *pb.Value) (Scalar, bool) {
	switch kind := value.GetKind().(type) {
	case *pb.Value_NullValue:
		return Scalar{Type: NullField}, kind.NullValue == pb.NullValue_NULL_VALUE_NULL
	case *pb.Value_BooleanValue:
		return Scalar{Type: BoolField, Bool: kind.BooleanValue}, true
	case *pb.Value_StringValue:
		return Scalar{Type: StringField, String: kind.StringValue}, true
	case *pb.Value_IntegerValue:
		return Scalar{Type: Int64Field, Int64: kind.IntegerValue}, true
	case *pb.Value_UnsignedIntegerValue:
		return Scalar{Type: Uint64Field, Uint64: kind.UnsignedIntegerValue}, true
	case *pb.Value_DoubleValue:
		return Scalar{Type: DoubleField, Double: kind.DoubleValue}, true
	case *pb.Value_DecimalValue:
		return Scalar{Type: DecimalField, Decimal: kind.DecimalValue}, true
	case *pb.Value_DateValue:
		d := kind.DateValue
		return Scalar{Type: DateField, Date: Date{Year: d.GetYear(), Month: d.GetMonth(), Day: d.GetDay()}}, d != nil
	case *pb.Value_TimestampValue:
		t := kind.TimestampValue
		return Scalar{Type: TimestampField, Timestamp: Timestamp{Seconds: t.GetSeconds(), Nanos: t.GetNanos()}}, t != nil
	default:
		return Scalar{}, false
	}
}
