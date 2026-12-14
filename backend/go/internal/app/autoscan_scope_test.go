package app_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Clementine33/preen/backend/internal/adapters/filesystem"
	"github.com/Clementine33/preen/backend/internal/adapters/sqlite"
	"github.com/Clementine33/preen/backend/internal/inventory"
	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/library/autoscan"
	"github.com/Clementine33/preen/backend/internal/library/scan"
	"github.com/Clementine33/preen/backend/internal/librarypath"
)

// A change batch inside one Work Root rescans only that root against a real
// library; a Classification Directory change rescans the whole library.
func TestChangedWorkRootScanOnRealLibrary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "cache.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = repo.Close() }()
		root := librarypath.CleanRootPath(filepath.ToSlash(t.TempDir()))
		write := func(rel string) {
			t.Helper()
			path := filepath.Join(filepath.FromSlash(root), filepath.FromSlash(rel))
			if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr != nil {
				t.Fatal(mkErr)
			}
			if writeErr := os.WriteFile(path, []byte("audio"), 0o600); writeErr != nil {
				t.Fatal(writeErr)
			}
		}
		has := func(rel string) bool {
			t.Helper()
			_, ok, readErr := repo.EntryByPath(librarypath.JoinRel(root, rel))
			if readErr != nil {
				t.Fatal(readErr)
			}
			return ok
		}
		write("音乐/RJ000001/a.mp3")
		write("音乐/RJ000002/b.mp3")
		libs := library.NewService(repo, nil, repo, filesystem.ResolveMember)
		lib, err := libs.Create("Music", root)
		if err != nil {
			t.Fatal(err)
		}
		entry := inventory.NewService(
			inventory.NewPipeline(
				sqlite.NewScanStaging(repo), filesystem.WalkRootEntriesParallel, filesystem.WalkFolderEntries, nil,
			),
			repo, nil, repo.UpdateLibraryScanState,
		)
		var events autoscan.WatchEvents
		watch := func(ctx context.Context, _ string, e autoscan.WatchEvents) error {
			events = e
			e.Ready()
			<-ctx.Done()
			return ctx.Err()
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s, err := autoscan.Start(ctx, libs, scan.New(entry, nil), watch,
			autoscan.Scope{WorkRoots: repo.ListLibraryWorkRoots, Resolve: filesystem.ResolveMember}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		s.Wake(lib.ID)
		synctest.Wait()
		if works, listErr := repo.ListLibraryWorkRoots(root); listErr != nil ||
			!slices.Equal(works, []string{"音乐/RJ000001", "音乐/RJ000002"}) {
			t.Fatalf("initial work roots %q, %v", works, listErr)
		}

		write("音乐/RJ000001/new.mp3")
		write("音乐/RJ000002/unseen.mp3")
		events.Emit("音乐/RJ000001", false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if !has("音乐/RJ000001/new.mp3") || has("音乐/RJ000002/unseen.mp3") || !has("音乐/RJ000002/b.mp3") {
			t.Fatal("work root change did not scan exactly its own root")
		}

		write("音乐/RJ000003/c.mp3")
		events.Emit("音乐", true)
		time.Sleep(time.Minute)
		synctest.Wait()
		works, err := repo.ListLibraryWorkRoots(root)
		if err != nil || !slices.Contains(works, "音乐/RJ000003") || !has("音乐/RJ000002/unseen.mp3") {
			t.Fatalf("classification change did not scan the whole library: %q, %v", works, err)
		}
		cancel()
		<-s.Done()
	})
}
