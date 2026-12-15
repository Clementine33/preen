package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/admission"
	"github.com/Clementine33/preen/backend/internal/inventory"
)

// factsStore is an in-memory inventory of files with unknown media facts.
type factsStore struct {
	mu       sync.Mutex
	missing  map[string]string // path -> format
	written  map[string]inventory.MediaFactsUpdate
	writeErr error
	counted  []string // the cursors MediaFactsCounts was asked at
}

func newFactsStore(n int) *factsStore {
	s := &factsStore{missing: map[string]string{}, written: map[string]inventory.MediaFactsUpdate{}}
	for i := range n {
		format := "audio/mpeg"
		if i%5 == 0 {
			format = "image/png"
		}
		s.missing[fmt.Sprintf("/lib/rj1/%04d", i)] = format
	}
	return s
}

func (s *factsStore) EntriesMissingMediaFacts(root, after string, limit int) ([]inventory.MediaCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []inventory.MediaCandidate
	for path, format := range s.missing {
		if path > after && (root == "" || strings.HasPrefix(path, root+"/")) {
			out = append(out, inventory.MediaCandidate{Path: path, Format: format})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out[:min(limit, len(out))], nil
}

func (s *factsStore) UpdateEntryMediaFacts(updates []inventory.MediaFactsUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeErr != nil {
		return s.writeErr
	}
	for _, u := range updates {
		delete(s.missing, u.Path)
		s.written[u.Path] = u
	}
	return nil
}

// MediaFactsCounts files each path under the library its first segment names
// ("/lib/..." is "lib"); outside a non-empty root nothing is pending.
func (s *factsStore) MediaFactsCounts(root, after string) ([]inventory.LibraryMediaCounts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counted = append(s.counted, after)
	byLib := map[string]*inventory.LibraryMediaCounts{}
	for path := range s.missing {
		id, _, _ := strings.Cut(path[1:], "/")
		c := byLib[id]
		if c == nil {
			c = &inventory.LibraryMediaCounts{LibraryID: id}
			byLib[id] = c
		}
		if path > after && (root == "" || strings.HasPrefix(path, root+"/")) {
			c.Pending++
		} else {
			c.Unmeasurable++
		}
	}
	var out []inventory.LibraryMediaCounts
	for _, c := range byLib {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LibraryID < out[j].LibraryID })
	return out, nil
}

func TestMediaFactsNotifyOnlyCommittedBatchesAndCoalesce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("write failure %v", fail), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := newFactsStore(130)
				if fail {
					store.writeErr = errors.New("write failed")
				}
				e := inventory.NewMediaEnricher(store, &slowProber{}, nil)
				changes, unsubscribe := e.Subscribe()
				<-changes // initial reload
				runEnricher(t, e)
				e.Kick()
				time.Sleep(time.Second)
				synctest.Wait()
				want := 1
				if fail {
					want = 0
				}
				if len(changes) != want {
					t.Errorf("pending signals = %d, want %d", len(changes), want)
				}
				if !fail {
					<-changes
					if missing, written := store.counts(); missing != 0 || written != 130 {
						t.Errorf("notification preceded commit: missing %d written %d", missing, written)
					}
				}
				unsubscribe()
				unsubscribe() // cancellation is idempotent
				store.mu.Lock()
				store.missing["/lib/another.wav"] = "audio/wav"
				store.mu.Unlock()
				e.Kick()
				time.Sleep(time.Second)
				if len(changes) != 0 {
					t.Error("unsubscribed reader received a notification")
				}
				fresh, stop := e.Subscribe()
				defer stop()
				if len(fresh) != 1 {
					t.Error("reconnecting reader missed the initial reload")
				}
			})
		})
	}
}

func (s *factsStore) counts() (missing, written int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.missing), len(s.written)
}

// slowProber takes 10ms a probe, stops when its context ends, and cannot
// measure the paths in fail. It counts what it was asked.
type slowProber struct {
	mu    sync.Mutex
	fail  map[string]bool
	asked int
}

func (p *slowProber) answer(ctx context.Context, path string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Millisecond):
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if p.fail[path] {
		return errors.New("unmeasurable")
	}
	return nil
}

func (p *slowProber) ImageDimensions(ctx context.Context, path string) (int, int, error) {
	if err := p.answer(ctx, path); err != nil {
		return 0, 0, err
	}
	return 1200, 900, nil
}

func (p *slowProber) AudioFacts(ctx context.Context, path string) (float64, int64, error) {
	if err := p.answer(ctx, path); err != nil {
		return 0, 0, err
	}
	return 185.5, 320000, nil
}

func (p *slowProber) askedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked
}

// runEnricher serves kicks until the test's bubble ends.
func runEnricher(t *testing.T, e *inventory.MediaEnricher) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestMediaEnricherMeasuresEveryCandidateOncePerKick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFactsStore(150) // more than two batches
		prober := &slowProber{fail: map[string]bool{"/lib/rj1/0007": true, "/lib/rj1/0100": true}}
		e := inventory.NewMediaEnricher(store, prober, nil)
		runEnricher(t, e)

		e.Kick()
		time.Sleep(time.Minute)
		missing, written := store.counts()
		if missing != 2 || written != 148 {
			t.Fatalf("missing %d, written %d; want the two unmeasurable left, the rest written", missing, written)
		}
		if u := store.written["/lib/rj1/0005"]; u.Width != 1200 || u.Height != 900 {
			t.Errorf("image fact = %+v", u)
		}
		if u := store.written["/lib/rj1/0001"]; u.DurationSec != 185.5 || u.Bitrate != 320000 {
			t.Errorf("audio facts = %+v", u)
		}
		// The unmeasurable stay NULL and are not retried until the next kick:
		// the count is the contract, a pass must not loop on broken files.
		if asked := prober.askedCount(); asked != 150 {
			t.Fatalf("probes after one kick = %d, want 150", asked)
		}
		e.Kick()
		time.Sleep(time.Minute)
		if asked := prober.askedCount(); asked != 152 {
			t.Errorf("probes after a second kick = %d, want 152 (only the two unknowns again)", asked)
		}
	})
}

func TestMediaEnricherYieldsToAScanAndResumes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := admission.NewGate(nil)
		store := newFactsStore(200)
		e := inventory.NewMediaEnricher(store, &slowProber{}, gate.BeginBackground)
		e.Workers = 4
		runEnricher(t, e)

		e.Kick()
		time.Sleep(25 * time.Millisecond) // mid-way through the first batch

		releaseScan, err := gate.BeginScan()
		if err != nil {
			t.Fatalf("a scan must preempt the pass, not be refused: %v", err)
		}
		// What was measured before the stop is already written: the scan only
		// starts after the pass's last write.
		_, atStop := store.counts()
		if atStop == 0 || atStop == 200 {
			t.Fatalf("written at the scan's start = %d, want the measured part of the first batch", atStop)
		}
		time.Sleep(10 * time.Second) // retries are refused while the scan runs
		if _, written := store.counts(); written != atStop {
			t.Fatalf("the pass wrote %d facts during the scan", written-atStop)
		}

		releaseScan()
		time.Sleep(time.Minute)
		if missing, _ := store.counts(); missing != 0 {
			t.Errorf("after the scan the pass must resume and finish; %d left", missing)
		}
	})
}

func TestMediaFactsStatusFollowsPreemptionAndResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := admission.NewGate(nil)
		e := inventory.NewMediaEnricher(newFactsStore(200), &slowProber{}, gate.BeginBackground)
		e.Workers = 4
		runEnricher(t, e)
		signals, release := e.SubscribeStatus()
		defer release()
		<-signals // connect-time signal
		if st := e.Status(); st.State != inventory.MediaFactsIdle || len(st.Libraries) != 0 {
			t.Fatalf("status before any pass = %+v", st)
		}

		e.Kick()
		time.Sleep(25 * time.Millisecond)
		if st := e.Status(); st.State != inventory.MediaFactsRunning {
			t.Fatalf("status during the pass = %+v, want running", st)
		}
		releaseScan, err := gate.BeginScan()
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if st := e.Status(); st.State != inventory.MediaFactsPaused {
			t.Fatalf("status after preemption = %+v, want paused", st)
		}
		time.Sleep(10 * time.Second) // retries are refused while the scan runs
		if st := e.Status(); st.State != inventory.MediaFactsPaused {
			t.Fatalf("status while refused = %+v, want paused", st)
		}

		releaseScan()
		for e.Status().State == inventory.MediaFactsPaused {
			time.Sleep(100 * time.Millisecond)
		}
		if st := e.Status(); st.State != inventory.MediaFactsRunning {
			t.Fatalf("status after resume = %+v, want running", st)
		}
		time.Sleep(time.Minute)
		if st := e.Status(); st.State != inventory.MediaFactsIdle || len(st.Libraries) != 0 {
			t.Errorf("status after the pass = %+v, want idle with nothing left", st)
		}
	})
}

func TestMediaFactsStatusSplitsAtTheCursorAndThrottlesBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFactsStore(400) // seven batches, a bit over 300ms each
		prober := &slowProber{
			fail: map[string]bool{"/lib/rj1/0007": true, "/lib/rj1/0100": true, "/lib/rj1/0300": true},
		}
		e := inventory.NewMediaEnricher(store, prober, nil)
		e.Workers = 2
		runEnricher(t, e)

		e.Kick()
		time.Sleep(400 * time.Millisecond) // first batch committed, under a second since the count
		if st := e.Status(); st.State != inventory.MediaFactsRunning || st.Libraries[0].Pending != 400 {
			t.Errorf("status inside the throttle window = %+v, want the start counts", st)
		}
		time.Sleep(time.Second) // the fourth batch (cursor 0255) ends past the window
		want := inventory.LibraryMediaCounts{LibraryID: "lib", Pending: 144, Unmeasurable: 2}
		if st := e.Status(); st.State != inventory.MediaFactsRunning || len(st.Libraries) != 1 ||
			st.Libraries[0] != want {
			t.Errorf("status after a committed batch = %+v, want %+v", st, want)
		}
		time.Sleep(time.Minute)
		want = inventory.LibraryMediaCounts{LibraryID: "lib", Unmeasurable: 3}
		if st := e.Status(); st.State != inventory.MediaFactsIdle || len(st.Libraries) != 1 || st.Libraries[0] != want {
			t.Errorf("status when idle = %+v, want every remaining file unmeasurable: %+v", st, want)
		}
	})
}

// TestMediaFactsKickWhilePausedRestartsThePass pins what "unmeasurable" means:
// a file added while the pass was paused at P, sorting before P, is pending
// again once the kicked pass resumes, is measured, and only files the pass
// measured and still could not are counted unmeasurable.
func TestMediaFactsKickWhilePausedRestartsThePass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := admission.NewGate(nil)
		store := newFactsStore(200)
		prober := &slowProber{fail: map[string]bool{"/lib/a/0002": true}}
		e := inventory.NewMediaEnricher(store, prober, gate.BeginBackground)
		e.Workers = 64
		runEnricher(t, e)

		e.Kick()
		time.Sleep(25 * time.Millisecond) // a batch or two done, cursor inside rj1
		releaseScan, err := gate.BeginScan()
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		store.mu.Lock()
		store.missing["/lib/a/0001"] = "audio/mpeg"
		store.missing["/lib/a/0002"] = "audio/mpeg"
		store.mu.Unlock()
		e.Kick()
		releaseScan()
		for e.Status().State == inventory.MediaFactsPaused {
			time.Sleep(time.Millisecond) // the pass runs well over a millisecond
		}
		st := e.Status()
		if st.State != inventory.MediaFactsRunning || len(st.Libraries) != 1 ||
			st.Libraries[0].Unmeasurable != 0 || st.Libraries[0].Pending < 2 {
			t.Fatalf("status after the resume = %+v, want the new files pending, none unmeasurable", st)
		}

		time.Sleep(time.Minute)
		store.mu.Lock()
		_, ok := store.written["/lib/a/0001"]
		store.mu.Unlock()
		if !ok {
			t.Error("the file added while paused was never measured")
		}
		want := inventory.LibraryMediaCounts{LibraryID: "lib", Unmeasurable: 1}
		if st := e.Status(); st.State != inventory.MediaFactsIdle || len(st.Libraries) != 1 || st.Libraries[0] != want {
			t.Errorf("status when idle = %+v, want only the unmeasurable file left: %+v", st, want)
		}
	})
}

// TestMediaFactsKickPendingAtTheEndContinuesWithoutIdle: a kick stored while
// the pass runs restarts it from the beginning at once, without an idle status
// in between and without one more pass afterwards.
func TestMediaFactsKickPendingAtTheEndContinuesWithoutIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFactsStore(10)
		prober := &slowProber{fail: map[string]bool{"/lib/rj1/0003": true}}
		e := inventory.NewMediaEnricher(store, prober, nil)
		runEnricher(t, e)

		e.Kick()
		time.Sleep(5 * time.Millisecond)
		e.Kick() // stored: the pass is mid-batch
		time.Sleep(time.Minute)

		// Ten probes, then the restart re-asks the one unknown file; a further
		// pass would ask it a third time.
		if asked := prober.askedCount(); asked != 11 {
			t.Errorf("probes = %d, want 11 (one pass plus the restart)", asked)
		}
		idles := 0
		store.mu.Lock()
		for _, after := range store.counted {
			if after == "\U0010FFFF" {
				idles++
			}
		}
		store.mu.Unlock()
		if idles != 1 {
			t.Errorf("idle published %d times, want once at the very end", idles)
		}
	})
}

// TestMediaFactsWithoutAKickTheCursorIsKept: a preemption alone resumes after
// the last finished batch instead of starting over.
func TestMediaFactsWithoutAKickTheCursorIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := admission.NewGate(nil)
		store := newFactsStore(200)
		prober := &slowProber{}
		e := inventory.NewMediaEnricher(store, prober, gate.BeginBackground)
		e.Workers = 64
		runEnricher(t, e)

		e.Kick()
		time.Sleep(25 * time.Millisecond)
		releaseScan, err := gate.BeginScan()
		if err != nil {
			t.Fatal(err)
		}
		releaseScan()
		time.Sleep(time.Minute)
		if missing, _ := store.counts(); missing != 0 {
			t.Fatalf("%d files left", missing)
		}
		if asked := prober.askedCount(); asked != 200 {
			t.Errorf("probes = %d, want 200: no file measured twice", asked)
		}
	})
}

// TestMediaFactsRootKickStaysInItsRoot: an Automatic Scan's kick probes only its
// library, keeps that scope across a preemption, and kicks for different roots
// are each served without becoming a global pass; a plain kick still spans
// every library.
func TestMediaFactsRootKickStaysInItsRoot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := admission.NewGate(nil)
		store := &factsStore{missing: map[string]string{}, written: map[string]inventory.MediaFactsUpdate{}}
		for _, lib := range []string{"/a", "/b", "/c"} {
			for i := range 100 {
				store.missing[fmt.Sprintf("%s/rj1/%04d", lib, i)] = "audio/mpeg"
			}
		}
		e := inventory.NewMediaEnricher(store, &slowProber{}, gate.BeginBackground)
		e.Workers = 4
		runEnricher(t, e)
		written := func(lib string) int {
			store.mu.Lock()
			defer store.mu.Unlock()
			n := 0
			for path := range store.written {
				if strings.HasPrefix(path, lib+"/") {
					n++
				}
			}
			return n
		}

		e.KickRoot("/b")
		time.Sleep(25 * time.Millisecond) // mid-way through /b's first batch
		releaseScan, err := gate.BeginScan()
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		// Only /b is pending: the paused pass will not visit the other libraries.
		for _, c := range e.Status().Libraries {
			if (c.LibraryID == "b") != (c.Pending > 0) {
				t.Errorf("status while /b's pass is paused: %+v", e.Status().Libraries)
			}
		}
		e.KickRoot("/a") // queued behind /b, not merged into it
		releaseScan()
		time.Sleep(time.Minute)
		if a, b, c := written("/a"), written("/b"), written("/c"); a != 100 || b != 100 || c != 0 {
			t.Fatalf("written a=%d b=%d c=%d, want both kicked roots done and /c untouched", a, b, c)
		}

		e.Kick()
		time.Sleep(time.Minute)
		if c := written("/c"); c != 100 {
			t.Errorf("a plain kick wrote %d of /c, want every library measured", c)
		}
	})
}

func TestMediaFactsRootExpiry(t *testing.T) {
	for _, preempt := range []bool{false, true} {
		t.Run(fmt.Sprintf("preempt=%t", preempt), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := admission.NewGate(nil)
				store := newFactsStore(1)
				store.missing["/other/song"] = "audio/mpeg"
				e := inventory.NewMediaEnricher(store, &slowProber{}, gate.BeginBackground)
				runEnricher(t, e)
				if preempt {
					e.KickRoot("/lib")
					synctest.Wait()
				}
				release, err := gate.BeginScan()
				if err != nil {
					t.Fatal(err)
				}
				if !preempt {
					e.KickRoot("/lib")
				}
				e.KickRoot("/other")
				synctest.Wait()
				if e.Status().State != inventory.MediaFactsPaused {
					t.Fatal(e.Status())
				}
				signals, stop := e.SubscribeStatus()
				defer stop()
				<-signals
				time.Sleep(10 * time.Minute)
				synctest.Wait()
				if len(signals) == 0 || e.Status().State != inventory.MediaFactsIdle {
					t.Errorf("missing idle notification: %+v", e.Status())
				}
				release()
				time.Sleep(time.Minute)
				if _, written := store.counts(); written != 0 {
					t.Errorf("expired requests wrote %d files", written)
				}
				e.KickRoot("/lib")
				time.Sleep(time.Second)
				if _, written := store.counts(); written != 1 {
					t.Errorf("fresh request wrote %d files", written)
				}
			})
		})
	}
}

func TestMediaFactsRootExpiresDuringAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFactsStore(1)
		released := false
		e := inventory.NewMediaEnricher(store, &slowProber{}, func(func()) (func(), error) {
			time.Sleep(10 * time.Minute)
			return func() { released = true }, nil
		})
		runEnricher(t, e)
		e.KickRoot("/lib")
		time.Sleep(11 * time.Minute)
		synctest.Wait()
		if _, written := store.counts(); !released || written != 0 || e.Status().State != inventory.MediaFactsIdle {
			t.Fatalf("released=%v written=%d status=%+v", released, written, e.Status())
		}
	})
}
