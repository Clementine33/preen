package scan_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library/scan"
)

type scanner struct {
	calls             []string
	req               inventory.Request
	admitErr, scanErr error
	enrolled          int
}

func (s *scanner) AdmitLibraryScan(root string) (func(), error) {
	s.calls = append(s.calls, "admit "+root)
	if s.admitErr != nil {
		return nil, s.admitErr
	}
	return func() { s.calls = append(s.calls, "release") }, nil
}

func (s *scanner) Scan(_ context.Context, req inventory.Request, _ func(inventory.Event)) (inventory.Result, error) {
	s.calls = append(s.calls, "scan")
	s.req = req
	return inventory.Result{IntakeEnrolled: s.enrolled}, s.scanErr
}

func (s *scanner) dispatch(id string) { s.calls = append(s.calls, "dispatch "+id) }

func TestManualLifecycle(t *testing.T) {
	failure := errors.New("failed")
	for _, tc := range []struct {
		name                  string
		admit, start, scanErr error
		want                  []string
	}{
		{"refused", failure, nil, nil, []string{"admit /music"}},
		{"stream failed", nil, failure, nil, []string{"admit /music", "start", "release"}},
		{"canceled", nil, nil, context.Canceled, []string{
			"admit /music", "start", "take lib", "scan", "finish", "end", "release",
		}},
		{"success", nil, nil, nil, []string{
			"admit /music", "start", "take lib", "scan", "finish", "end", "release", "dispatch lib",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &scanner{admitErr: tc.admit, scanErr: tc.scanErr}
			manual := scan.New(s, s.dispatch).Manual(func(id string) ([]string, func(error)) {
				s.calls = append(s.calls, "take "+id)
				return []string{"a"}, func(err error) {
					if !errors.Is(err, tc.scanErr) {
						t.Fatalf("finish: %v", err)
					}
					s.calls = append(s.calls, "finish")
				}
			})
			err := manual(t.Context(), scan.Target{LibraryID: "lib", RootPath: "/music"}, true, scan.Stream{
				Start: func() error {
					s.calls = append(s.calls, "start")
					return tc.start
				},
				End: func(_ inventory.Result, err error) {
					if !errors.Is(err, tc.scanErr) {
						t.Fatalf("end: %v", err)
					}
					s.calls = append(s.calls, "end")
				},
			})
			if !errors.Is(err, tc.admit) || !slices.Equal(s.calls, tc.want) {
				t.Fatalf("calls %v, err %v", s.calls, err)
			}
			if tc.admit == nil && tc.start == nil && (!s.req.Full || s.req.Automatic ||
				!slices.Equal(s.req.DirtyDirectories, []string{"a"})) {
				t.Fatalf("manual request: %+v", s.req)
			}
		})
	}
}

func TestAutomaticSettlesFailedPreparationBeforeRelease(t *testing.T) {
	for _, atCheck := range []bool{false, true} {
		s := &scanner{}
		admitted, err := scan.New(s, s.dispatch).
			Automatic(t.Context(), scan.Target{RootPath: "/music"}, func() (scan.Batch, error) {
				b := scan.Batch{Finish: func(err error) {
					if !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
					s.calls = append(s.calls, "finish")
				}}
				if atCheck {
					b.Check = func() error { return context.Canceled }
					return b, nil
				}
				return b, context.Canceled
			})
		if !admitted || !errors.Is(err, context.Canceled) ||
			!slices.Equal(s.calls, []string{"admit /music", "finish", "release"}) {
			t.Fatalf("admitted %t, calls %v, err %v", admitted, s.calls, err)
		}
	}
}

func TestAutomaticDispatchAfterRelease(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enrolled int
		err      error
		dispatch bool
	}{
		{"no additions", 0, nil, false},
		{"new copies", 2, nil, true},
		{"failed", 1, errors.New("failed"), false},
		{"canceled", 1, context.Canceled, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &scanner{enrolled: tc.enrolled, scanErr: tc.err}
			service := scan.New(s, s.dispatch)
			target := scan.Target{LibraryID: "lib", RootPath: "/music"}
			admitted, err := service.Automatic(t.Context(), target, func() (scan.Batch, error) {
				s.calls = append(s.calls, "take")
				return scan.Batch{Finish: func(scanErr error) {
					if !errors.Is(scanErr, tc.err) {
						t.Fatalf("finish: %v", scanErr)
					}
					s.calls = append(s.calls, "finish")
				}}, nil
			})
			want := []string{"admit /music", "take", "scan", "finish", "release"}
			if tc.dispatch {
				want = append(want, "dispatch lib")
			}
			if !admitted || !errors.Is(err, tc.err) || !slices.Equal(s.calls, want) {
				t.Fatalf("admitted %t, calls %v, err %v", admitted, s.calls, err)
			}
		})
	}
}
