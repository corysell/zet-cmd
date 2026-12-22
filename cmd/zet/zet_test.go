package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/internal/test/sqltest"
)

// TestMain doubles as the zet binary, so tests can run whole commands and Git
// can call back into the merge driver.
func TestMain(m *testing.M) {
	if os.Getenv("ZET_TEST_MAIN") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestLinksSurviveRebuild(t *testing.T) {
	zr, _ := startup(t)
	one, two := createZet(t, zr, "A title one"), createZet(t, zr, "A title two")
	three := createZet(t, zr, "A title three")
	put(t, three.Path, three.Content+"\nSee [["+one.Slug+"]]\nand [["+two.Slug+"]]")
	three, err := Save(zr, three.Path)
	check(t, err)
	for range 2 {
		if len(three.Links) != 2 || strings.Count(three.Links[0].ID+" "+three.Links[1].ID, one.ID) != 1 || strings.Count(three.Links[0].ID+" "+three.Links[1].ID, two.ID) != 1 {
			t.Fatal(three.Links)
		}
		wipe(t, zr)
		check(t, Sync(zr))
		three = &model.Zettel{ID: three.ID}
		check(t, zr.Get(context.Background(), three))
	}
}

func TestHistoryOrder(t *testing.T) {
	zr, _ := startup(t)
	for _, title := range []string{"one", "two", "three"} {
		createZet(t, zr, title)
	}
	history, err := History(zr)
	check(t, err)
	var titles []string
	for _, z := range history {
		titles = append(titles, z.Title)
	}
	if got := strings.Join(titles, " "); got != "three two one" {
		t.Fatal(got)
	}
}

func startup(t *testing.T) (repository.ZettelRepository, *config.Config) {
	cfg := config.NewWithPath(t.TempDir())
	db := sqltest.CreateDatabase(t, cfg)
	return repository.NewZettelRepository(db, cfg), cfg
}

func createZet(t *testing.T, zr repository.ZettelRepository, title string) *model.Zettel {
	t.Helper()
	zet, err := New(zr, title)
	check(t, err)
	return zet
}

// wipe empties the index, as if .zet.db had been deleted.
func wipe(t *testing.T, zr repository.ZettelRepository) {
	t.Helper()
	_, err := sqltest.CreateDatabase(t, zr.Config()).DB.Exec("delete from zettel")
	check(t, err)
}
