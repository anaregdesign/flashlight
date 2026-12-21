package document

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateFieldPath(t *testing.T) {
	for _, tc := range []struct {
		name     string
		segments []string
		want     error
	}{
		{name: "empty key", segments: []string{""}},
		{name: "literal punctuation", segments: []string{"a.b", "back`tick", `back\slash`}},
		{name: "bytes at limit", segments: []string{strings.Repeat("界", 341), "."}},
		{name: "bytes over limit", segments: []string{strings.Repeat("界", 341), ".."}, want: ErrResourceLimit},
		{name: "segments at limit", segments: make([]string, MaxValueDepth)},
		{name: "segments over limit", segments: make([]string, MaxValueDepth+1), want: ErrResourceLimit},
		{name: "no segments", want: ErrInvalidArgument},
		{name: "invalid UTF-8", segments: []string{"parent", "\xff"}, want: ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateFieldPath(tc.segments); !errors.Is(err, tc.want) {
				t.Fatalf("ValidateFieldPath returned %v, want %v", err, tc.want)
			}
		})
	}
}
