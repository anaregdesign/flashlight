package sdk

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
)

// DocumentMask selects document fields using Firestore-style field paths.
// Dots separate map keys. Enclose a literal key such as `risk.score` in
// backticks and escape backticks and backslashes within quoted keys.
// Two backticks select a key whose name is empty.
// For reads, a nil mask selects all fields and a nonnil empty mask selects
// only the key and timestamps. For patches, either empty form selects no fields.
type DocumentMask []string

func (mask DocumentMask) toProto() (*flashlightv1.DocumentMask, error) {
	paths := make([]*flashlightv1.FieldPath, len(mask))
	for i, path := range mask {
		segments, err := parseFieldPath(path)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("field mask path %d: %w", i+1, err))
		}
		paths[i] = &flashlightv1.FieldPath{Segments: segments}
	}
	return &flashlightv1.DocumentMask{FieldPaths: paths}, nil
}

func (mask DocumentMask) toOptionalProto() (*flashlightv1.DocumentMask, error) {
	if mask == nil {
		return nil, nil
	}
	return mask.toProto()
}

func parseFieldPath(path string) ([]string, error) {
	if !utf8.ValidString(path) {
		return nil, errors.New("path must be valid UTF-8")
	}
	var segments []string
	for {
		segment, rest, err := parseFieldPathSegment(path)
		if err != nil {
			return nil, err
		}
		segments = append(segments, segment)
		if rest == "" {
			return segments, nil
		}
		if rest[0] != '.' {
			return nil, errors.New("expected a dot between field names")
		}
		path = rest[1:]
	}
}

func parseFieldPathSegment(path string) (segment, rest string, err error) {
	if path == "" {
		return "", "", errors.New("expected a field name")
	}
	if path[0] == '`' {
		return parseQuotedFieldName(path)
	}
	if !simpleFieldNameStart(path[0]) {
		return "", "", errors.New("expected a simple or backtick-quoted field name")
	}
	end := 1
	for end < len(path) && (simpleFieldNameStart(path[end]) || '0' <= path[end] && path[end] <= '9') {
		end++
	}
	return path[:end], path[end:], nil
}

func simpleFieldNameStart(b byte) bool {
	return b == '_' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

func parseQuotedFieldName(path string) (segment, rest string, err error) {
	var name strings.Builder
	for i := 1; i < len(path); i++ {
		switch path[i] {
		case '`':
			return name.String(), path[i+1:], nil
		case '\\':
			i++
			if i == len(path) || path[i] != '`' && path[i] != '\\' {
				return "", "", errors.New("expected a backtick or backslash after a backslash in a quoted field name")
			}
		}
		name.WriteByte(path[i])
	}
	return "", "", errors.New("unterminated backtick-quoted field name")
}
