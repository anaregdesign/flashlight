package hitchstore

import (
	"encoding/binary"
	"testing"

	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestRecentWritesBoundedByBackingStorage(t *testing.T) {
	var recent recentWrites
	key := func(n uint64) []byte { return binary.BigEndian.AppendUint64([]byte{documentPrefix}, n) }
	// Short values in larger buffers must still consume their retained capacity.
	const n = 2 * recentWriteBudget / (64 << 10)
	for i := range uint64(n) {
		rev := binary.BigEndian.AppendUint64(nil, i+1)
		recent.remember([]*kv.Mutation{
			hitch.PutMutation(key(i), make([]byte, 1, 64<<10)),
			hitch.PutMutation([]byte{indexEntryPrefix, 1}, []byte("covering")),
		}, rev)
		clear(rev)
		if recent.used > recentWriteBudget || recent.used < 0 || recent.order.Len() != len(recent.byKey) {
			t.Fatalf("invalid cache accounting at write %d: %d bytes, %d entries", i, recent.used, recent.order.Len())
		}
	}
	if recent.take([][]byte{key(0)}) != nil || recent.take([][]byte{{indexEntryPrefix, 1}}) != nil {
		t.Fatal("retained an evicted row or a covering record")
	}
	got := recent.take([][]byte{key(n - 1)})
	if len(got) != 1 || binary.BigEndian.Uint64(got[0].GetRecord().GetRevision()) != n {
		t.Fatal("missing latest write or aliased revision")
	}
	for i := range uint64(n) {
		recent.take([][]byte{key(i)})
	}
	if recent.used != 0 || len(recent.byKey) != 0 || recent.order.Len() != 0 {
		t.Fatal("consumed records retained storage")
	}
}
