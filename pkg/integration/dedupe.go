package integration

import (
	"container/list"
	"context"
	"sync"
)

// DefaultDedupeSize is how many event ids the default [Deduper]
// remembers.
const DefaultDedupeSize = 10000

// Deduper drops the events already handled: the server delivers each
// event at least once, and the same event may come by webhook and over
// the WebSocket. It must be safe for concurrent use.
type Deduper interface {
	// Seen tells whether an event was handled before.
	Seen(ctx context.Context, installation, eventID string) bool
	// Handled remembers an event once handled: one whose handlers did
	// not finish is handled again when it comes back.
	Handled(ctx context.Context, installation, eventID string)
}

// MemoryDeduper is a [Deduper] remembering the last ids it saw, in
// memory.
type MemoryDeduper struct {
	mtx   sync.Mutex
	size  int
	order *list.List
	ids   map[string]*list.Element
}

// NewMemoryDeduper creates a [MemoryDeduper] remembering size ids.
func NewMemoryDeduper(size int) *MemoryDeduper {
	return &MemoryDeduper{size: max(size, 1), order: list.New(), ids: map[string]*list.Element{}}
}

// Seen tells whether an event is among the last ones handled.
func (d *MemoryDeduper) Seen(_ context.Context, installation, eventID string) bool {
	d.mtx.Lock()
	defer d.mtx.Unlock()
	_, ok := d.ids[installation+"/"+eventID]
	return ok
}

// Handled remembers an event, forgetting the oldest past its size.
func (d *MemoryDeduper) Handled(_ context.Context, installation, eventID string) {
	key := installation + "/" + eventID
	d.mtx.Lock()
	defer d.mtx.Unlock()
	if el, ok := d.ids[key]; ok {
		d.order.MoveToFront(el)
		return
	}
	d.ids[key] = d.order.PushFront(key)
	if d.order.Len() > d.size {
		oldest := d.order.Back()
		d.order.Remove(oldest)
		oldestKey, _ := oldest.Value.(string)
		delete(d.ids, oldestKey)
	}
}
