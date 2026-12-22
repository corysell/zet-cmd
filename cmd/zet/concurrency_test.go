package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/internal/test/sqltest"
)

func countRows(t *testing.T, zr repository.ZettelRepository) int {
	t.Helper()
	all, err := zr.ListAll(context.Background())
	check(t, err)
	return len(all)
}

// A full sync whose disk snapshot predates a note created by another
// process must not delete that note's row.
func TestStaleSyncKeepsNewerRows(t *testing.T) {
	zr, _ := startup(t)
	old, err := New(zr, "Old note")
	check(t, err)
	snapshot, _, err := collection(zr)
	check(t, err)

	newer, err := New(zr, "Created after snapshot")
	check(t, err)
	gone, err := New(zr, "Deleted after snapshot")
	check(t, err)
	check(t, os.Remove(gone.Path))

	check(t, zr.Index(context.Background(), snapshot, true, ""))
	ids := map[string]bool{}
	all, err := zr.ListAll(context.Background())
	check(t, err)
	for _, z := range all {
		ids[z.ID] = true
	}
	if !ids[old.ID] || !ids[newer.ID] {
		t.Fatalf("stale sync dropped a live note: %v", ids)
	}
	if ids[gone.ID] {
		t.Fatal("row of a deleted file survived the sync")
	}
	// The next sync with a fresh snapshot still reconciles normally.
	check(t, os.Remove(old.Path))
	check(t, Sync(zr))
	if n := countRows(t, zr); n != 1 {
		t.Fatalf("want 1 row after removing a file, got %d", n)
	}
}

// Separate connections stand in for separate zet processes: every note
// created while others create notes and run full syncs ends up indexed,
// and nobody sees SQLITE_BUSY.
func TestConcurrentCreateAndSync(t *testing.T) {
	cfg := config.NewWithPath(t.TempDir())
	sqltest.CreateDatabase(t, cfg) // migrate once up front, like a first run
	const workers = 12
	repos := make([]repository.ZettelRepository, workers)
	for i := range repos {
		repos[i] = repository.NewZettelRepository(sqltest.CreateDatabase(t, cfg), cfg)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i, zr := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := New(zr, fmt.Sprintf("Concurrent %d", i)); err != nil {
				errs <- fmt.Errorf("new %d: %w", i, err)
			}
			if i%2 == 0 {
				if err := Sync(zr); err != nil {
					errs <- fmt.Errorf("sync %d: %w", i, err)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	files, _, err := collection(repos[0])
	check(t, err)
	if n := countRows(t, repos[0]); len(files) != workers || n != workers {
		t.Fatalf("files=%d rows=%d, want %d each", len(files), n, workers)
	}
}
