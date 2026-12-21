// Package shape checks Go-only message shapes before either backend uses them.
// A typed nil oneof wrapper or a cyclic graph has no valid wire representation.
package shape

import (
	"errors"
	"reflect"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
)

const MaxValueDepth = 32

func invalid() error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New("missing Protobuf value"))
}

func missing(wrapper any) bool {
	v := reflect.ValueOf(wrapper)
	return v.Kind() != reflect.Pointer || v.IsNil()
}

// Scalars checks exact and range operands. Bounds can be omitted.
func Scalars(tuple []*pb.Scalar, bounds *pb.Range) error {
	for _, v := range tuple {
		if missingScalar(v) {
			return invalid()
		}
	}
	for _, v := range []*pb.Scalar{bounds.GetLower(), bounds.GetUpper()} {
		if v != nil && missingScalar(v) {
			return invalid()
		}
	}
	return nil
}

func missingScalar(v *pb.Scalar) bool {
	if missing(v.GetValue()) {
		return true
	}
	switch scalar := v.GetValue().(type) {
	case *pb.Scalar_DateValue:
		return scalar.DateValue == nil
	case *pb.Scalar_TimestampValue:
		return scalar.TimestampValue == nil
	}
	return false
}

// Body bounds traversal before Protobuf sizing, reflection or encoding.
func Body(body *pb.MapValue) error { return fields(body, 1) }

func fields(body *pb.MapValue, depth int) error {
	if body == nil {
		return invalid()
	}
	if depth > MaxValueDepth {
		return tooDeep()
	}
	for _, v := range body.Fields {
		if err := value(v, depth); err != nil {
			return err
		}
	}
	return nil
}

func tooDeep() error {
	return connect.NewError(connect.CodeResourceExhausted, errors.New("document exceeds nesting limit"))
}

func value(v *pb.Value, depth int) error {
	if missing(v.GetKind()) {
		return invalid()
	}
	switch k := v.GetKind().(type) {
	case *pb.Value_MapValue:
		return fields(k.MapValue, depth+1)
	case *pb.Value_ArrayValue:
		if k.ArrayValue == nil {
			return invalid()
		}
		if depth >= MaxValueDepth {
			return tooDeep()
		}
		for _, item := range k.ArrayValue.Values {
			if err := value(item, depth+1); err != nil {
				return err
			}
		}
	case *pb.Value_DateValue:
		if k.DateValue == nil {
			return invalid()
		}
	case *pb.Value_TimestampValue:
		if k.TimestampValue == nil {
			return invalid()
		}
	}
	return nil
}
