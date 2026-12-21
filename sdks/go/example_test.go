package sdk_test

import (
	"fmt"

	"github.com/anaregdesign/flashlight/sdks/go"
)

func ExampleTypedPutOperation() {
	key := sdk.Key{Collection: "orders", ID: "order-7"}
	body := &sdk.MapValue{Fields: map[string]*sdk.Value{
		"status": {Kind: &sdk.Value_StringValue{StringValue: "pending"}},
		"due":    {Kind: &sdk.Value_DateValue{DateValue: &sdk.Date{Year: 2027, Month: 1, Day: 5}}},
		"paid":   {Kind: &sdk.Value_NullValue{NullValue: sdk.NullValue_NULL_VALUE_NULL}},
	}}
	// Submit this operation with Namespace.Apply or return it from a transaction.
	order := sdk.TypedPutOperation(key, body, sdk.Exists(false))
	_ = order
}

func ExampleQuery() {
	// Select pending orders due before January 5.
	query := sdk.Query{
		Collection:  "orders",
		Index:       "by_status_and_due",
		EqualPrefix: []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "pending"}}},
		NextRange: &sdk.Range{Upper: &sdk.Scalar{Value: &sdk.Scalar_DateValue{
			DateValue: &sdk.Date{Year: 2027, Month: 1, Day: 5},
		}}},
	}
	fmt.Println(query.EqualPrefix[0].GetStringValue(), query.NextRange.Upper.GetDateValue().GetDay())
	// Output: pending 5
}
