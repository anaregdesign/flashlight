package document

import (
	"math"
	"unicode/utf8"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/proto"
)

// ValidateBody checks the types, depth, and encoded size of a document body.
func ValidateBody(body *flashlightv1.MapValue) error {
	if err := validateObject(body, 1); err != nil {
		return err
	}
	if proto.Size(body) > MaxBodyBytes {
		return ErrResourceLimit
	}
	return nil
}

func validateObject(body *flashlightv1.MapValue, depth int) error {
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

func validateValue(value *flashlightv1.Value, depth int) error {
	switch kind := value.GetKind().(type) {
	case *flashlightv1.Value_NullValue:
		if kind.NullValue != flashlightv1.NullValue_NULL_VALUE_NULL {
			return ErrInvalidArgument
		}
	case *flashlightv1.Value_BooleanValue, *flashlightv1.Value_IntegerValue, *flashlightv1.Value_UnsignedIntegerValue:
	case *flashlightv1.Value_StringValue:
		if !utf8.ValidString(kind.StringValue) {
			return ErrInvalidArgument
		}
	case *flashlightv1.Value_DoubleValue:
		if math.IsNaN(kind.DoubleValue) || math.IsInf(kind.DoubleValue, 0) {
			return ErrInvalidArgument
		}
	case *flashlightv1.Value_DecimalValue:
		return ValidateDecimal(kind.DecimalValue)
	case *flashlightv1.Value_DateValue:
		if kind.DateValue == nil {
			return ErrInvalidArgument
		}
		return (Date{Year: kind.DateValue.GetYear(), Month: kind.DateValue.GetMonth(), Day: kind.DateValue.GetDay()}).Validate()
	case *flashlightv1.Value_TimestampValue:
		if kind.TimestampValue.CheckValid() != nil {
			return ErrInvalidArgument
		}
	case *flashlightv1.Value_MapValue:
		return validateObject(kind.MapValue, depth+1)
	case *flashlightv1.Value_ArrayValue:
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
func IndexFieldValue(body *flashlightv1.MapValue, field IndexField) (Scalar, bool) {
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
func ScalarValue(value *flashlightv1.Value) (Scalar, bool) {
	switch kind := value.GetKind().(type) {
	case *flashlightv1.Value_NullValue:
		return Scalar{Type: NullField}, kind.NullValue == flashlightv1.NullValue_NULL_VALUE_NULL
	case *flashlightv1.Value_BooleanValue:
		return Scalar{Type: BoolField, Bool: kind.BooleanValue}, true
	case *flashlightv1.Value_StringValue:
		return Scalar{Type: StringField, String: kind.StringValue}, true
	case *flashlightv1.Value_IntegerValue:
		return Scalar{Type: Int64Field, Int64: kind.IntegerValue}, true
	case *flashlightv1.Value_UnsignedIntegerValue:
		return Scalar{Type: Uint64Field, Uint64: kind.UnsignedIntegerValue}, true
	case *flashlightv1.Value_DoubleValue:
		return Scalar{Type: DoubleField, Double: kind.DoubleValue}, true
	case *flashlightv1.Value_DecimalValue:
		return Scalar{Type: DecimalField, Decimal: kind.DecimalValue}, true
	case *flashlightv1.Value_DateValue:
		d := kind.DateValue
		return Scalar{Type: DateField, Date: Date{Year: d.GetYear(), Month: d.GetMonth(), Day: d.GetDay()}}, d != nil
	case *flashlightv1.Value_TimestampValue:
		t := kind.TimestampValue
		return Scalar{Type: TimestampField, Timestamp: Timestamp{Seconds: t.GetSeconds(), Nanos: t.GetNanos()}}, t != nil
	default:
		return Scalar{}, false
	}
}
