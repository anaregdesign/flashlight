package document

import (
	"errors"
	"strings"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestFieldMaskPathLimits(t *testing.T) {
	for _, test := range []struct {
		name string
		path []string
		err  error
	}{
		{name: "missing segments", err: ErrInvalidArgument},
		{name: "invalid UTF-8", path: []string{"invalid\xff"}, err: ErrInvalidArgument},
		{name: "nested", path: []string{"alpha", "Name_2"}},
		{name: "Unicode", path: []string{"日本語"}},
		{name: "literal punctuation", path: []string{"literal.dots", "one`tick\\slash"}},
		{name: "empty segment", path: []string{""}},
		{name: "maximum depth", path: make([]string, MaxValueDepth)},
		{name: "maximum bytes", path: []string{strings.Repeat("!", MaxFieldPathBytes)}},
		{name: "excess depth", path: make([]string, MaxValueDepth+1), err: ErrResourceLimit},
		{name: "excess bytes", path: []string{strings.Repeat("a", MaxFieldPathBytes+1)}, err: ErrResourceLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseFieldMask([][]string{test.path}); !errors.Is(err, test.err) {
				t.Errorf("ParseFieldMask = %v, want %v", err, test.err)
			}
		})
	}
	if _, err := ParseFieldMask(make([][]string, MaxMaskPaths+1)); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("oversized mask = %v, want resource limit", err)
	}
}

func TestFieldMaskUpdateRejectsOverlaps(t *testing.T) {
	for _, paths := range [][][]string{
		{{"a"}, {"a", "b"}}, {{"a", "b"}, {"a"}}, {{"a", "b"}, {"a", "b"}}, {{"a"}, {"a"}},
	} {
		mask := mustFieldMask(t, paths...)
		if err := mask.ValidateUpdate(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("mask %q validated for update: %v", paths, err)
		}
		if _, err := mask.Merge(nil, nil); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("Merge with %q = %v, want invalid argument", paths, err)
		}
	}
	for _, paths := range [][][]string{
		{}, {{"a"}, {"a0"}}, {{"a", "first"}, {"a", "second"}}, {{"__name__"}}, {{"a.b"}, {"a", "b"}},
	} {
		if err := mustFieldMask(t, paths...).ValidateUpdate(); err != nil {
			t.Errorf("valid mask %q rejected for update: %v", paths, err)
		}
	}
}

func TestFieldMaskProjectionReusesSelectedFields(t *testing.T) {
	body := maskTestBody(t, `{
		"profile":{"email":"hello@example.com","name":{"first":"A","last":"B"},"ignored":4},
		"profile.email":"literal",
		"one`+"`"+`tick\\slash":true,
		"__name__":"literal-name",
		"":{"empty-key":1},
		"parent":{"unselected":true},
		"array":[{"field":"value"}],
		"all":{"keep1":1,"keep2":2}
	}`)
	doc := &flashlightv1.Document{
		Key:        &flashlightv1.DocumentKey{Collection: "users", Id: "a"},
		CreateTime: &timestamppb.Timestamp{Seconds: 1, Nanos: 2000},
		UpdateTime: &timestamppb.Timestamp{Seconds: 2, Nanos: 3000},
		Fields:     body.Fields,
	}
	before := proto.CloneOf(doc)
	mask := mustFieldMask(t,
		[]string{"profile", "email"}, []string{"profile", "name", "first"}, []string{"profile.email"}, []string{"__name__"},
		[]string{"one`tick\\slash"}, []string{"", "empty-key"}, []string{"parent", "missing"}, []string{"array", "0", "field"},
		[]string{"all", "keep1"}, []string{"all"}, []string{"all"}, []string{"missing", "path"},
	)
	want := maskTestBody(t, `{
		"profile":{"email":"hello@example.com","name":{"first":"A"}},
		"profile.email":"literal",
		"one`+"`"+`tick\\slash":true,
		"__name__":"literal-name",
		"":{"empty-key":1},
		"all":{"keep1":1,"keep2":2}
	}`)
	got := mask.Project(doc)
	if !proto.Equal(projectedMaskBody(got), want) || !proto.Equal(got.GetKey(), doc.GetKey()) ||
		!proto.Equal(got.GetCreateTime(), doc.GetCreateTime()) || !proto.Equal(got.GetUpdateTime(), doc.GetUpdateTime()) {
		t.Fatalf("projected %v, want fields %v and original metadata", got, want)
	}

	if !proto.Equal(doc, before) {
		t.Fatalf("projection changed the source: %v", doc)
	}
	if got.Key != doc.Key || got.CreateTime != doc.CreateTime || got.UpdateTime != doc.UpdateTime ||
		got.Fields["all"] != doc.Fields["all"] || got.Fields["profile"] == doc.Fields["profile"] ||
		got.Fields["profile"].GetMapValue().Fields["email"] != doc.Fields["profile"].GetMapValue().Fields["email"] {
		t.Fatal("projection did not reuse metadata, selected subtrees, and selected leaves")
	}

	empty := mustFieldMask(t)
	result := empty.Project(doc)
	if len(result.GetFields()) != 0 || !proto.Equal(result.GetKey(), doc.GetKey()) ||
		!proto.Equal(result.GetCreateTime(), doc.GetCreateTime()) || !proto.Equal(result.GetUpdateTime(), doc.GetUpdateTime()) {
		t.Fatalf("empty mask returned %v", result)
	}
	if empty.Project(nil) != nil {
		t.Fatal("projecting a nil document returned a document")
	}
}

func TestFieldMaskMergeCopiesChangedMapsAndDeletesMissingValues(t *testing.T) {
	current := maskTestBody(t, `{
		"users":{"profile":{"display":"old","keep":1},"obsolete":true,"empty_after_delete":{"only":"x"}},
		"literal.dot":"old",
		"scalar":7,
		"array":[1,{"name":"unchanged"}],
		"array_to_map":["one","two"],
		"source_shape":{"target":true,"keep":true}
	}`)
	incoming := maskTestBody(t, `{
		"users":{"profile":{"display":"new","ignored":"drop"},"unmasked":"ignore"},
		"literal.dot":null,
		"scalar":{"desired":"created"},
		"new":{"nested":{"path":3},"ignored":false},
		"array":["ignore"],
		"array_to_map":{"0":"new map value"},
		"source_shape":"not a map"
	}`)
	want := maskTestBody(t, `{
		"users":{"profile":{"display":"new","keep":1},"empty_after_delete":{}},
		"literal.dot":null,
		"scalar":{"desired":"created"},
		"new":{"nested":{"path":3}},
		"array":[1,{"name":"unchanged"}],
		"array_to_map":{"0":"new map value"},
		"source_shape":{"keep":true}
	}`)
	currentBefore, incomingBefore := proto.CloneOf(current), proto.CloneOf(incoming)
	mask := mustFieldMask(t,
		[]string{"users", "profile", "display"}, []string{"users", "obsolete"}, []string{"users", "empty_after_delete", "only"},
		[]string{"literal.dot"}, []string{"scalar", "desired"}, []string{"new", "nested", "path"}, []string{"array", "0"},
		[]string{"array_to_map", "0"},
		[]string{"source_shape", "target"}, []string{"missing", "deep"},
	)
	got, err := mask.Merge(current, incoming)
	if err != nil || !proto.Equal(got, want) {
		t.Fatalf("merged %v, want %v, err %v", got, want, err)
	}

	if !proto.Equal(current, currentBefore) || !proto.Equal(incoming, incomingBefore) {
		t.Fatal("merging changed its inputs")
	}
	currentUsers := current.Fields["users"].GetMapValue()
	incomingProfile := incoming.Fields["users"].GetMapValue().Fields["profile"].GetMapValue()
	mergedUsers := got.Fields["users"].GetMapValue()
	mergedProfile := mergedUsers.Fields["profile"].GetMapValue()
	if got == current || mergedUsers == currentUsers || mergedProfile == currentUsers.Fields["profile"].GetMapValue() ||
		got.Fields["array"] != current.Fields["array"] || got.Fields["literal.dot"] != incoming.Fields["literal.dot"] ||
		mergedProfile.Fields["display"] != incomingProfile.Fields["display"] ||
		mergedProfile.Fields["keep"] != currentUsers.Fields["profile"].GetMapValue().Fields["keep"] {
		t.Fatal("merge did not copy changed maps or reuse unaffected values")
	}

	for _, paths := range [][][]string{nil, {{"missing", "deep"}}, {{"users", "missing", "path"}}, {{"array", "0"}}} {
		noOp, err := mustFieldMask(t, paths...).Merge(current, incoming)
		if err != nil || noOp != current {
			t.Fatalf("no-op mask %q changed the document: %v, %v", paths, noOp, err)
		}
	}
	created, err := mustFieldMask(t, []string{"new", "nested", "path"}).Merge(nil, incoming)
	if want := maskTestBody(t, `{"new":{"nested":{"path":3}}}`); err != nil || !proto.Equal(created, want) {
		t.Fatalf("partial create got %v, want %v, err %v", created, want, err)
	}
	deleted, err := mustFieldMask(t, []string{"a"}).Merge(maskTestBody(t, `{"a":1,"b":2}`), nil)
	if want := maskTestBody(t, `{"b":2}`); err != nil || !proto.Equal(deleted, want) {
		t.Fatalf("partial delete got %v, want %v, err %v", deleted, want, err)
	}
	empty, err := mustFieldMask(t, []string{"a", "b"}).Merge(nil, nil)
	if err != nil || empty == nil || len(empty.GetFields()) != 0 {
		t.Fatalf("merge of missing documents = %v, %v", empty, err)
	}
}

func mustFieldMask(t *testing.T, paths ...[]string) FieldMask {
	t.Helper()
	mask, err := ParseFieldMask(paths)
	if err != nil {
		t.Fatalf("ParseFieldMask(%q): %v", paths, err)
	}
	return mask
}

func maskTestBody(t *testing.T, data string) *flashlightv1.MapValue {
	t.Helper()
	body, err := flashlightv1.ParseJSONObject([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func projectedMaskBody(doc *flashlightv1.Document) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: doc.GetFields()}
}
