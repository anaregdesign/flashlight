package hitchstore

import (
	"bytes"
	"container/list"
	"sync"

	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
)

// recentWrites holds only locally encoded document records from acknowledged
// writes. It is a source of speculative inputs to Apply, never of read results.
type recentWrites struct {
	mu    sync.Mutex
	byKey map[string]*list.Element
	order list.List
	used  int
}

// Charge both copies of the key, backing capacities and a fixed allowance for
// the map, list and record. The allowance also bounds the number of tiny rows.
const recentWriteBudget = 16 << 20

func recordCost(r *kv.Record) int {
	return 512 + len(r.Key) + cap(r.Key) + cap(r.Value) + cap(r.Revision)
}

func (c *recentWrites) remove(e *list.Element) *kv.Record {
	r := c.order.Remove(e).(*kv.Record)
	delete(c.byKey, string(r.Key))
	c.used -= recordCost(r)
	return r
}

// The caller owns all key claims. Consume the entries even on a partial miss,
// so an aborted, canceled or uncertain attempt never leaves its inputs behind.
func (c *recentWrites) take(keys [][]byte) []*kv.BatchGetResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	results := make([]*kv.BatchGetResult, len(keys))
	complete := true
	for i, key := range keys {
		e := c.byKey[string(key)]
		if e == nil {
			complete = false
			continue
		}
		results[i] = &kv.BatchGetResult{Record: c.remove(e)}
	}
	if !complete {
		return nil
	}
	return results
}

// All puts in a committed Hitch Apply share one revision. Document values
// (including deletion markers) and keys are private immutable encodings.
// Never retain covering records, SDK responses or caller-owned bodies.
func (c *recentWrites) remember(mutations []*kv.Mutation, revision []byte) {
	if len(revision) == 0 {
		return
	}
	revision = bytes.Clone(revision)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byKey == nil {
		c.byKey = make(map[string]*list.Element)
	}
	for _, m := range mutations {
		if m.Key[0] != documentPrefix {
			continue
		}
		r := &kv.Record{Key: m.Key, Value: m.GetPutValue(), Revision: revision}
		c.byKey[string(r.Key)] = c.order.PushBack(r)
		c.used += recordCost(r)
		for c.used > recentWriteBudget {
			c.remove(c.order.Front())
		}
	}
}
