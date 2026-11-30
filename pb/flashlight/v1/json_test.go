package flashlightv1_test

import (
	"math"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/proto"
)

func TestParseJSONObjectPreservesTypedNumbersAndShape(t *testing.T) {
	obj, err := flashlightv1.ParseJSONObject([]byte(`{
		"nested": {
			"numbers": [-9223372036854775808, 9007199254740993, 18446744073709551615, 18446744073709551616, 1.2300e-300, -0]
		},
		"null": null, "boolean": false, "date": "2026-11-30", "empty": {}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	fields := obj.GetFields()
	values := fields["nested"].GetMapValue().GetFields()["numbers"].GetArrayValue().GetValues()
	want := []*flashlightv1.Value{
		{Kind: &flashlightv1.Value_IntegerValue{IntegerValue: math.MinInt64}},
		{Kind: &flashlightv1.Value_IntegerValue{IntegerValue: 9007199254740993}},
		{Kind: &flashlightv1.Value_UnsignedIntegerValue{UnsignedIntegerValue: math.MaxUint64}},
		{Kind: &flashlightv1.Value_DecimalValue{DecimalValue: "18446744073709551616"}},
		{Kind: &flashlightv1.Value_DecimalValue{DecimalValue: "1.2300e-300"}},
		{Kind: &flashlightv1.Value_IntegerValue{IntegerValue: 0}},
	}
	if len(values) != len(want) {
		t.Fatalf("parsed %d numbers, want %d", len(values), len(want))
	}
	for i, value := range values {
		if !proto.Equal(value, want[i]) {
			t.Errorf("number %d = %v, want %v", i, value, want[i])
		}
	}
	if fields["null"].GetNullValue() != flashlightv1.NullValue_NULL_VALUE_NULL ||
		!proto.Equal(fields["boolean"], &flashlightv1.Value{Kind: &flashlightv1.Value_BooleanValue{BooleanValue: false}}) ||
		fields["date"].GetStringValue() != "2026-11-30" || fields["empty"].GetMapValue() == nil {
		t.Fatalf("parsed scalar or object shape incorrectly: %v", fields)
	}
}

func TestParseJSONObjectRejectsInvalidInput(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{"repeat":1,"repeat":2}`,
		`{"nested":{"field":false,"\u0066ield":true}}`,
		`{"field":1}{}`, `{"field":NaN}`, `{"field":01}`,
		`{"field":[1,]}`, `{"field":`, "{\"field\":\"\xff\"}",
		`{"\ud800":"value"}`, `{"field":"\udfff"}`,
		`{"nested":[{"\udc00":"value"}]}`, `{"nested":["\ud800\u0041"]}`,
		`{"field":"\ud800\ud800"}`, `{"field":"\ud800\\udc00"}`,
		`{"field":"\udc00\ud800"}`, `{"field":"\ud800\""}`,
	} {
		if out, err := flashlightv1.ParseJSONObject([]byte(raw)); err == nil || out != nil {
			t.Errorf("ParseJSONObject(%q) = %v, %v, want an error", raw, out, err)
		}
	}
}

func TestParseJSONObjectPreservesValidUnicodeEscapes(t *testing.T) {
	obj, err := flashlightv1.ParseJSONObject([]byte(`{
		"\uD83D\udE00": {
			"pair": "\uD800\uDc00\udbff\udfff",
			"replacement": "�\uFFFD",
			"escaped": "\"\\ud800",
			"escapedAndPair": "\\\ud83d\ude00"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	fields := obj.GetFields()["😀"].GetMapValue().GetFields()
	for name, want := range map[string]string{
		"pair":           "\U00010000\U0010ffff",
		"replacement":    "\ufffd\ufffd",
		"escaped":        `"\ud800`,
		"escapedAndPair": `\😀`,
	} {
		if got := fields[name].GetStringValue(); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
