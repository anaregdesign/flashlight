package hitchstore

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
)

func TestIndexScalarOrderAndLength(t *testing.T) {
	exponent := strings.Repeat("9", 1000)
	tests := map[string][]document.Scalar{
		"string": {
			{Type: document.StringField, String: ""},
			{Type: document.StringField, String: "\x00"},
			{Type: document.StringField, String: "a"},
			{Type: document.StringField, String: "a\x00"},
			{Type: document.StringField, String: "é"},
		},
		"int64": {
			{Type: document.Int64Field, Int64: math.MinInt64},
			{Type: document.Int64Field, Int64: -1},
			{Type: document.Int64Field, Int64: 0},
			{Type: document.Int64Field, Int64: math.MaxInt64},
		},
		"uint64": {
			{Type: document.Uint64Field, Uint64: 0},
			{Type: document.Uint64Field, Uint64: 1 << 63},
			{Type: document.Uint64Field, Uint64: math.MaxUint64},
		},
		"double": {
			{Type: document.DoubleField, Double: -math.MaxFloat64},
			{Type: document.DoubleField, Double: -math.SmallestNonzeroFloat64},
			{Type: document.DoubleField, Double: 0},
			{Type: document.DoubleField, Double: math.SmallestNonzeroFloat64},
			{Type: document.DoubleField, Double: math.MaxFloat64},
		},
		"bool": {
			{Type: document.BoolField, Bool: false},
			{Type: document.BoolField, Bool: true},
		},
		"date": {
			{Type: document.DateField, Date: document.Date{Year: 1, Month: 1, Day: 1}},
			{Type: document.DateField, Date: document.Date{Year: 2000, Month: 2, Day: 29}},
			{Type: document.DateField, Date: document.Date{Year: 2000, Month: 3, Day: 1}},
			{Type: document.DateField, Date: document.Date{Year: 9999, Month: 12, Day: 31}},
		},
		"timestamp": {
			{Type: document.TimestampField, Timestamp: document.Timestamp{Seconds: -62135596800}},
			{Type: document.TimestampField, Timestamp: document.Timestamp{Seconds: -1, Nanos: 999999999}},
			{Type: document.TimestampField, Timestamp: document.Timestamp{}},
			{Type: document.TimestampField, Timestamp: document.Timestamp{Nanos: 1}},
			{Type: document.TimestampField, Timestamp: document.Timestamp{Seconds: 253402300799, Nanos: 999999999}},
		},
		"decimal": decimalIndexScalars(
			"-1e"+exponent, "-1e1000", "-10", "-1.23456", "-1.2345", "-1.2", "-1", "-1e-3", "-1e-"+exponent,
			"0", "1e-"+exponent, "1e-1000", "0.001", "1", "1.01", "1.1", "1.2345", "1.23456", "9.99", "10", "1e1000", "1e"+exponent,
		),
		"null": {{Type: document.NullField}},
	}
	for name, values := range tests {
		t.Run(name, func(t *testing.T) {
			var previous []byte
			for _, value := range values {
				key, err := appendIndexScalar(nil, value.Type, value)
				if err != nil {
					t.Fatal(err)
				}
				length, err := indexScalarSize(append(bytes.Clone(key), "next-field"...), value.Type)
				if err != nil || length != len(key) {
					t.Fatalf("key %x consumed %d of %d bytes, err = %v", key, length, len(key), err)
				}
				if previous != nil && bytes.Compare(previous, key) >= 0 {
					t.Fatalf("key %x does not sort before %x", previous, key)
				}
				previous = key
			}
		})
	}
}

func TestIndexScalarCanonicalValues(t *testing.T) {
	for _, values := range [][]document.Scalar{
		decimalIndexScalars("12.3000", "1.23e1", "123e-1", "0.123E+2"),
		decimalIndexScalars("0", "-0", "-0.000e+"+strings.Repeat("9", 1000)),
		decimalIndexScalars("1e10", "10e9", "0.1e11", "1e+00010"),
		{{Type: document.DoubleField, Double: 0}, {Type: document.DoubleField, Double: math.Copysign(0, -1)}},
	} {
		want, err := appendIndexScalar(nil, values[0].Type, values[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range values[1:] {
			got, err := appendIndexScalar(nil, value.Type, value)
			if err != nil || !bytes.Equal(want, got) {
				t.Fatalf("equivalent %s values encoded as %x and %x, err = %v", value.Type, want, got, err)
			}
		}
	}
}

func TestInvalidIndexScalars(t *testing.T) {
	invalid := []document.Scalar{
		{Type: document.StringField, String: "a\xff"},
		{Type: document.DoubleField, Double: math.NaN()},
		{Type: document.DoubleField, Double: math.Inf(-1)},
		{Type: document.DateField, Date: document.Date{Year: 1900, Month: 2, Day: 29}},
		{Type: document.TimestampField, Timestamp: document.Timestamp{Nanos: -1}},
		{Type: document.TimestampField, Timestamp: document.Timestamp{Seconds: 253402300800}},
	}
	invalid = append(invalid, decimalIndexScalars("", "01", "+1", "-", "1.", ".1", "1e", "1e+", "1e1 ", "1x")...)
	for _, value := range invalid {
		if _, err := appendIndexScalar(nil, value.Type, value); !errors.Is(err, document.ErrInvalidArgument) {
			t.Errorf("invalid %s operand accepted: %v", value.Type, err)
		}
	}
	long := "1e" + strings.Repeat("9", document.MaxIndexDecimalBytes)
	if err := document.ValidateDecimal(long); err != nil {
		t.Fatalf("valid document decimal rejected: %v", err)
	}
	if _, err := appendIndexScalar(nil, document.DecimalField, decimalIndexScalars(long)[0]); !errors.Is(err, document.ErrResourceLimit) {
		t.Errorf("oversized decimal operand accepted: %v", err)
	}
	for kind, data := range map[document.FieldType][]byte{
		document.BoolField:    {2},
		document.NullField:    {1},
		document.DateField:    {0, 0, 0, 0},
		document.DecimalField: {2, 1, 0, 0, '1'},
	} {
		if _, err := indexScalarSize(data, kind); !errors.Is(err, errInvalidIndexKey) {
			t.Errorf("invalid encoded %s accepted: %v", kind, err)
		}
	}
}

func TestTypedIndexQueryBoundsAndPagination(t *testing.T) {
	ctx := t.Context()
	definition := document.IndexDefinition{
		Collection: "orders",
		Name:       "by_expiry_and_amount",
		Fields: []document.IndexField{
			{Path: []string{"item", "expires"}, Type: document.NullField},
			{Path: []string{"item", "amount"}, Type: document.DecimalField},
		},
	}
	space := hitchtest.New()
	if err := Initialize(ctx, space, []document.IndexDefinition{definition}); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, space, nil)
	if err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	var puts []document.Operation
	for _, fixture := range []struct {
		id     string
		amount string
		expiry *flashlightv1.Value
	}{
		{id: "negative", amount: "-1e2"},
		{id: "zero", amount: "-0"},
		{id: "small", amount: "0.0001"},
		{id: "equal-a", amount: "1.20"},
		{id: "equal-b", amount: "12e-1"},
		{id: "large", amount: "1e10000"},
		{id: "non-null", amount: "0.5", expiry: &flashlightv1.Value{Kind: &flashlightv1.Value_StringValue{StringValue: "today"}}},
	} {
		expiry := fixture.expiry
		if expiry == nil {
			expiry = &flashlightv1.Value{Kind: &flashlightv1.Value_NullValue{NullValue: flashlightv1.NullValue_NULL_VALUE_NULL}}
		}
		item := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
			"expires": expiry,
			"amount":  {Kind: &flashlightv1.Value_DecimalValue{DecimalValue: fixture.amount}},
		}}
		puts = append(puts, document.Operation{
			Key:  document.Key{Collection: definition.Collection, ID: fixture.id},
			Kind: document.Put,
			Body: &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
				"item": {Kind: &flashlightv1.Value_MapValue{MapValue: item}},
			}},
		})
	}
	if _, err := service.Apply(ctx, puts); err != nil {
		t.Fatal(err)
	}
	query := document.Query{
		Collection:  definition.Collection,
		Index:       definition.Name,
		EqualPrefix: []document.Scalar{{Type: document.NullField}},
		NextRange: &document.QueryRange{
			Lower: &document.Scalar{Type: document.DecimalField, Decimal: "0"},
			Upper: &document.Scalar{Type: document.DecimalField, Decimal: "1.2"},
		},
		PageSize: 1,
	}
	page, err := service.Query(ctx, query, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Documents) != 1 || page.Documents[0].GetKey().GetId() != "zero" || page.NextToken == "" {
		t.Fatalf("first page = %+v", page)
	}
	query.PageToken = page.NextToken
	checkIDs := func(want ...string) {
		t.Helper()
		got, err := service.Query(ctx, query, nil)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, doc := range got.Documents {
			ids = append(ids, doc.GetKey().GetId())
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("query IDs = %v, want %v", ids, want)
		}
	}
	checkIDs("small")
	query.PageToken = ""
	query.NextRange = nil
	query.PageSize = 0
	query.EqualPrefix = append(query.EqualPrefix, document.Scalar{Type: document.DecimalField, Decimal: "0.12e1"})
	checkIDs("equal-a", "equal-b")
}

func decimalIndexScalars(values ...string) []document.Scalar {
	scalars := make([]document.Scalar, len(values))
	for i, value := range values {
		scalars[i] = document.Scalar{Type: document.DecimalField, Decimal: value}
	}
	return scalars
}
