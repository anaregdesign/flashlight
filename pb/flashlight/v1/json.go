package flashlightv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"
)

// Match encoding/json's nesting bound when using its streaming token API.
const maxJSONConversionDepth = 10000

// ParseJSONObject converts one UTF-8 JSON object to a typed MapValue.
// It rejects duplicate keys and trailing input. Integers use int64 when they
// fit and then uint64 when possible, with -0 represented as int64 zero. Other
// numbers keep their exact JSON literals as decimals. Strings stay strings,
// including date and timestamp strings.
func ParseJSONObject(raw []byte) (*MapValue, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("document JSON must be UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if token != json.Delim('{') {
		return nil, errors.New("document JSON must be an object")
	}
	obj, err := parseJSONObject(decoder, 1)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("unexpected value after document JSON object")
	}
	return obj, nil
}

func parseJSONObject(decoder *json.Decoder, depth int) (*MapValue, error) {
	fields := make(map[string]*Value)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("expected JSON object field name")
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("duplicate JSON object field %q", key)
		}
		value, err := parseJSONValue(decoder, depth)
		if err != nil {
			return nil, err
		}
		fields[key] = value
	}
	if err := closeJSONContainer(decoder, '}'); err != nil {
		return nil, err
	}
	return &MapValue{Fields: fields}, nil
}

func parseJSONArray(decoder *json.Decoder, depth int) (*ArrayValue, error) {
	array := &ArrayValue{}
	for decoder.More() {
		value, err := parseJSONValue(decoder, depth)
		if err != nil {
			return nil, err
		}
		array.Values = append(array.Values, value)
	}
	if err := closeJSONContainer(decoder, ']'); err != nil {
		return nil, err
	}
	return array, nil
}

func closeJSONContainer(decoder *json.Decoder, delimiter json.Delim) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token != delimiter {
		return fmt.Errorf("expected closing JSON delimiter %q", delimiter)
	}
	return nil
}

func parseJSONValue(decoder *json.Decoder, depth int) (*Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case nil:
		return &Value{Kind: &Value_NullValue{NullValue: NullValue_NULL_VALUE_NULL}}, nil
	case bool:
		return &Value{Kind: &Value_BooleanValue{BooleanValue: value}}, nil
	case string:
		return &Value{Kind: &Value_StringValue{StringValue: value}}, nil
	case json.Number:
		return parseJSONNumber(value), nil
	case json.Delim:
		if depth == maxJSONConversionDepth {
			return nil, errors.New("document JSON nesting exceeds conversion limit")
		}
		switch value {
		case '{':
			object, err := parseJSONObject(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			return &Value{Kind: &Value_MapValue{MapValue: object}}, nil
		case '[':
			array, err := parseJSONArray(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			return &Value{Kind: &Value_ArrayValue{ArrayValue: array}}, nil
		}
	}
	return nil, errors.New("expected JSON value")
}

func parseJSONNumber(number json.Number) *Value {
	if integer, err := number.Int64(); err == nil {
		return &Value{Kind: &Value_IntegerValue{IntegerValue: integer}}
	}
	if integer, err := strconv.ParseUint(number.String(), 10, 64); err == nil {
		return &Value{Kind: &Value_UnsignedIntegerValue{UnsignedIntegerValue: integer}}
	}
	return &Value{Kind: &Value_DecimalValue{DecimalValue: number.String()}}
}
