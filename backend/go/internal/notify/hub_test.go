package notify_test

import (
	"testing"

	"github.com/Clementine33/preen/backend/internal/notify"
)

func TestBurstCoalescesToOnePendingSignal(t *testing.T) {
	var h notify.Hub
	ch, release := h.Subscribe(false)
	defer release()
	select {
	case <-ch:
		t.Fatal("unprimed subscriber had a signal")
	default:
	}
	h.Notify()
	h.Notify()
	h.Notify()
	<-ch
	select {
	case <-ch:
		t.Fatal("burst delivered more than one signal")
	default:
	}
	primed, release2 := h.Subscribe(true)
	defer release2()
	<-primed
}

func TestLibraryHubCoalescesPerSubscriber(t *testing.T) {
	var h notify.LibraryHub
	slow, release := h.Subscribe()
	defer release()
	fast, stop := h.Subscribe()
	defer stop()
	for _, id := range []string{"a", "b", "a"} {
		h.Notify(id)
		batch := <-fast
		if _, ok := batch[id]; !ok || len(batch) != 1 {
			t.Fatalf("fast batch = %v, want only %s", batch, id)
		}
	}
	batch := <-slow
	_, a := batch["a"]
	_, b := batch["b"]
	if !a || !b || len(batch) != 2 || len(slow) != 0 {
		t.Fatalf("slow batch = %v, want a and b together", batch)
	}
}
