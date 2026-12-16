package hitchstore

import (
	"context"
	"errors"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
)

type unavailableScanSpace struct {
	Keyspace
	scans int
}

func (s *unavailableScanSpace) Scan(context.Context, *kv.ScanRequest) (*kv.ScanResponse, error) {
	s.scans++
	return nil, errors.New("unexpected Hitch Scan")
}

func TestEmptyQueryRangeSkipsHitchScan(t *testing.T) {
	space, _ := indexedFixture(t, 1)
	noScan := &unavailableScanSpace{Keyspace: space}
	service := document.NewService("test", openFixture(t, noScan))
	bound := &document.Scalar{Type: document.StringField, String: "open"}
	query := document.Query{Collection: "orders", Index: "status-0",
		NextRange: &document.QueryRange{Lower: bound, Upper: bound}}
	page, err := service.Query(t.Context(), query, nil)
	if err != nil || len(page.Documents) != 0 || page.NextToken != "" || noScan.scans != 0 {
		t.Fatalf("empty range: page=%+v, scans=%d, error=%v", page, noScan.scans, err)
	}
	query.PageToken = "@"
	if _, err := service.Query(t.Context(), query, nil); !errors.Is(err, document.ErrInvalidArgument) || noScan.scans != 0 {
		t.Fatalf("empty range with invalid token: scans=%d, error=%v", noScan.scans, err)
	}
}
