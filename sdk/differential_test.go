//go:build leandiff

package sdk

import (
	"encoding/json"
	"os"
	"testing"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestLeanSDK(t *testing.T) {
	var cases struct {
		Keys []struct {
			Collection, ID string
			Valid          bool
		}
	}
	data, err := os.ReadFile(os.Getenv("FLASHLIGHT_LEAN_CASES"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Keys) != 274 {
		t.Fatalf("key cases: %d", len(cases.Keys))
	}
	for _, k := range cases.Keys {
		msg := &pb.WatchChangesResponse{
			Changes: []*pb.DocumentChange{{
				EventId: make([]byte, 32), UpdateTime: &timestamppb.Timestamp{},
				Key: &pb.DocumentKey{Collection: k.Collection, Id: k.ID},
			}},
			EndOffset: 1, AckToken: make([]byte, 32),
		}
		if _, err := decodeDelivery(msg); (err == nil) != k.Valid {
			t.Errorf("collection=%q id=%q valid=%t, decode error %v", k.Collection, k.ID, k.Valid, err)
		}
	}
	t.Logf("checked %d Watch keys", len(cases.Keys))
}
