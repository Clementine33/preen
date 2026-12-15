package notify

import "sync"

// LibraryIDs is one batch of changed libraries.
type LibraryIDs map[string]struct{}

// LibraryHub batches changed library IDs independently for each subscriber.
type LibraryHub struct {
	mu   sync.Mutex
	subs map[chan LibraryIDs]struct{}
}

// Subscribe returns future batches and a function to stop receiving them.
func (h *LibraryHub) Subscribe() (<-chan LibraryIDs, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = make(map[chan LibraryIDs]struct{})
	}
	ch := make(chan LibraryIDs, 1)
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, ch)
	}
}

// Notify adds id to each pending batch without waiting for readers.
func (h *LibraryHub) Notify(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		// Only publishers send, under mu. Taking the batch gives us exclusive
		// ownership and leaves the single slot free for the updated batch.
		var pending LibraryIDs
		select {
		case pending = <-ch:
		default:
			pending = make(LibraryIDs)
		}
		pending[id] = struct{}{}
		ch <- pending
	}
}
