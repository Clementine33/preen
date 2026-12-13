//go:build !linux

package filesystem

import (
	"context"
	"errors"

	"github.com/Clementine33/preen/backend/internal/library/autoscan"
)

func Watch(_ func(context.Context, string) ([]string, error)) autoscan.Watch {
	return func(context.Context, string, func(), func(string)) error {
		return errors.New("library watch unavailable on this platform")
	}
}
