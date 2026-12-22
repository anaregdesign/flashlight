//go:build leandiff

package management

import (
	"encoding/json"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"os"
	"testing"
)

func TestLeanScale(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("FLASHLIGHT_LEAN_CASES"))
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Scale []struct {
			Count, Observed, Page uint32
			Revision, Actual      uint64
			Same, Accepted        bool
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases.Scale) != 288 {
		t.Fatalf("cases %d, err %v", len(cases.Scale), err)
	}
	for _, v := range cases.Scale {
		if document.MatchesLayout(v.Count, v.Revision, v.Observed, v.Actual, v.Same) != v.Accepted || pageEnd(256, v.Count) != v.Page {
			t.Fatalf("layout mismatch %+v", v)
		}
	}
}
