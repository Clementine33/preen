//go:build linux || windows

package filesystem_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

func TestCanceledWatchSkipsRootOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	missing := filepath.Join(t.TempDir(), "missing")
	if err := filesystem.Watch(nil)(ctx, missing, autoscan.WatchEvents{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
