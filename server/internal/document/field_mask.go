package document

import (
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
)

const MaxMaskPaths = 128

// FieldMask is an immutable selection of document field paths.
type FieldMask struct {
	root      fieldMaskNode
	metadata  bool
	conflicts bool
}

type fieldMaskNode struct {
	selected bool
	children map[string]*fieldMaskNode
}

// ParseFieldMask parses dot-separated names. Backticks quote a literal segment;
// backslash escapes a backtick or backslash within a quoted segment.
func ParseFieldMask(paths []string) (FieldMask, error) {
	if len(paths) > MaxMaskPaths {
		return FieldMask{}, ErrResourceLimit
	}
	var mask FieldMask
	for i, raw := range paths {
		if raw == "__name__" {
			mask.metadata = true
			continue
		}
		path, err := parseMaskPath(raw)
		if err != nil {
			return FieldMask{}, fmt.Errorf("field mask path %d: %w", i+1, err)
		}
		node := &mask.root
		for _, name := range path {
			mask.conflicts = mask.conflicts || node.selected
			if node.children == nil {
				node.children = make(map[string]*fieldMaskNode)
			}
			child := node.children[name]
			if child == nil {
				child = &fieldMaskNode{}
				node.children[name] = child
			}
			node = child
		}
		mask.conflicts = mask.conflicts || node.selected || len(node.children) > 0
		node.selected = true
	}
	return mask, nil
}

func parseMaskPath(raw string) ([]string, error) {
	if len(raw) > MaxFieldPathBytes {
		return nil, ErrResourceLimit
	}
	if raw == "" || !utf8.ValidString(raw) {
		return nil, ErrInvalidArgument
	}
	var path []string
	for {
		if len(path) == MaxValueDepth {
			return nil, ErrResourceLimit
		}
		var name, rest string
		if raw[0] == '`' {
			var err error
			name, rest, err = quotedMaskSegment(raw)
			if err != nil {
				return nil, err
			}
		} else {
			end := strings.IndexByte(raw, '.')
			if end < 0 {
				end = len(raw)
			}
			name, rest = raw[:end], raw[end:]
			if !simpleMaskSegment(name) {
				return nil, ErrInvalidArgument
			}
		}
		path = append(path, name)
		if rest == "" {
			return path, nil
		}
		if rest[0] != '.' || len(rest) == 1 {
			return nil, ErrInvalidArgument
		}
		raw = rest[1:]
	}
}

func simpleMaskSegment(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || i > 0 && '0' <= c && c <= '9' {
			continue
		}
		return false
	}
	return true
}

func quotedMaskSegment(raw string) (name, rest string, err error) {
	var decoded strings.Builder
	start := 1
	for i := 1; i < len(raw); i++ {
		switch raw[i] {
		case '`':
			if start == 1 {
				return raw[1:i], raw[i+1:], nil
			}
			decoded.WriteString(raw[start:i])
			return decoded.String(), raw[i+1:], nil
		case '\\':
			if i+1 >= len(raw) || raw[i+1] != '\\' && raw[i+1] != '`' {
				return "", "", ErrInvalidArgument
			}
			decoded.WriteString(raw[start:i])
			i++
			decoded.WriteByte(raw[i])
			start = i + 1
		}
	}
	return "", "", ErrInvalidArgument
}

// ValidateUpdate rejects metadata paths and overlapping field assignments.
func (m FieldMask) ValidateUpdate() error {
	if m.metadata {
		return fmt.Errorf("field mask selects the document name: %w", ErrInvalidArgument)
	}
	if m.conflicts {
		return fmt.Errorf("field mask contains duplicate or overlapping paths: %w", ErrInvalidArgument)
	}
	return nil
}

// Project returns document metadata and selected fields, omitting missing
// fields and subpaths through arrays. An empty mask returns metadata only.
// The result can share subtrees and metadata with doc. Treat both as immutable.
func (m FieldMask) Project(doc *flashlightv1.Document) *flashlightv1.Document {
	if doc == nil {
		return nil
	}
	return &flashlightv1.Document{
		Key:        doc.GetKey(),
		CreateTime: doc.GetCreateTime(),
		UpdateTime: doc.GetUpdateTime(),
		Fields:     projectMaskFields(doc.GetFields(), m.root.children),
	}
}

func projectMaskFields(fields map[string]*flashlightv1.Value, nodes map[string]*fieldMaskNode) map[string]*flashlightv1.Value {
	var result map[string]*flashlightv1.Value
	for name, node := range nodes {
		value, ok := fields[name]
		if !ok {
			continue
		}
		if !node.selected {
			children := projectMaskFields(value.GetMapValue().GetFields(), node.children)
			if len(children) == 0 {
				continue
			}
			value = maskMapValue(nil, children)
		}
		if result == nil {
			result = make(map[string]*flashlightv1.Value)
		}
		result[name] = value
	}
	return result
}

// Merge applies selected fields from incoming, deleting selected fields absent
// from incoming. Only maps along changed paths are copied. The result can share
// subtrees with current and incoming, so callers must treat them as immutable.
func (m FieldMask) Merge(current, incoming *flashlightv1.MapValue) (*flashlightv1.MapValue, error) {
	if err := m.ValidateUpdate(); err != nil {
		return nil, err
	}
	fields := mergeMaskFields(current.GetFields(), incoming.GetFields(), m.root.children)
	if fields != nil {
		return replaceMaskMapFields(current, fields), nil
	}
	if current == nil {
		return &flashlightv1.MapValue{}, nil
	}
	return current, nil
}

// mergeMaskFields reports changes by returning a newly allocated map. A nil
// result means the original map is unchanged.
func mergeMaskFields(current, incoming map[string]*flashlightv1.Value, nodes map[string]*fieldMaskNode) map[string]*flashlightv1.Value {
	var result map[string]*flashlightv1.Value
	for name, node := range nodes {
		old, hadOld := current[name]
		value, present := incoming[name]
		if !node.selected {
			children := mergeMaskFields(old.GetMapValue().GetFields(), value.GetMapValue().GetFields(), node.children)
			if children == nil {
				continue
			}
			value, present = maskMapValue(old, children), true
		}
		if hadOld == present && old == value {
			continue
		}
		if result == nil {
			result = maps.Clone(current)
			if result == nil {
				result = make(map[string]*flashlightv1.Value)
			}
		}
		if present {
			result[name] = value
		} else {
			delete(result, name)
		}
	}
	return result
}

func maskMapValue(old *flashlightv1.Value, fields map[string]*flashlightv1.Value) *flashlightv1.Value {
	oldMap := old.GetMapValue()
	value := &flashlightv1.Value{Kind: &flashlightv1.Value_MapValue{MapValue: replaceMaskMapFields(oldMap, fields)}}
	if oldMap != nil {
		if unknown := old.ProtoReflect().GetUnknown(); len(unknown) != 0 {
			value.ProtoReflect().SetUnknown(unknown)
		}
	}
	return value
}

func replaceMaskMapFields(old *flashlightv1.MapValue, fields map[string]*flashlightv1.Value) *flashlightv1.MapValue {
	value := &flashlightv1.MapValue{Fields: fields}
	if old != nil {
		if unknown := old.ProtoReflect().GetUnknown(); len(unknown) != 0 {
			value.ProtoReflect().SetUnknown(unknown)
		}
	}
	return value
}
