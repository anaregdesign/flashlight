// Package documenttest builds typed fixtures for the server tests.
package documenttest

import pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"

// Object converts a JSON fixture and panics if its contents are invalid.
func Object(json string) *pb.MapValue {
	object, err := pb.ParseJSONObject([]byte(json))
	if err != nil {
		panic(err)
	}
	return object
}

// Fields wraps the fields returned by a Document so tests can compare Maps.
func Fields(doc *pb.Document) *pb.MapValue {
	return &pb.MapValue{Fields: doc.GetFields()}
}
