//go:build !linux && !windows

package filesystem

import (
	"context"
	"errors"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

func Watch(_ func(context.Context, string) ([]string, error)) autoscan.Watch {
	return func(context.Context, string, autoscan.WatchEvents) error {
		return errors.New("library watch unavailable on this platform")
	}
}
