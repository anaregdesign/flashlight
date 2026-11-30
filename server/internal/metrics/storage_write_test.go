package metrics

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/anaregdesign/tarp"
)

func TestStorageWriteCapacityErrors(t *testing.T) {
	m := New()
	for _, cause := range []error{syscall.ENOSPC, syscall.EDQUOT, tarp.ErrNoSpace, syscall.EIO} {
		m.ObserveStorageWriteError(&tarp.OpError{Operation: "apply", Outcome: tarp.NotApplied, Err: cause})
	}
	m.ObserveStorageWriteError(nil)

	response := httptest.NewRecorder()
	m.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	lines := strings.Split(response.Body.String(), "\n")
	for _, want := range []string{
		`flashlight_storage_write_capacity_errors_total{reason="filesystem_full"} 1`,
		`flashlight_storage_write_capacity_errors_total{reason="quota"} 1`,
		`flashlight_storage_write_capacity_errors_total{reason="reserve"} 1`,
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("scrape missing %q", want)
		}
	}
}
