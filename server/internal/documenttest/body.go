// Package documenttest builds typed fixtures for the server tests.
package documenttest

import flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"

// Object converts a JSON fixture and panics if its contents are invalid.
func Object(json string) *flashlightv1.MapValue {
	object, err := flashlightv1.ParseJSONObject([]byte(json))
	if err != nil {
		panic(err)
	}
	return object
}

// Fields wraps the fields returned by a Document so tests can compare Maps.
func Fields(doc *flashlightv1.Document) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: doc.GetFields()}
}
