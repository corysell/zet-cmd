package migrate

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/database"
	"github.com/pressly/goose/v3"
)

func TestUpgradeFrom020(t *testing.T) {
	cfg := config.NewWithPath(t.TempDir())
	db := database.NewDatabase(database.NewDatabaseOptions{URL: cfg.DatabaseURL, MaxOpenConnections: 1, MaxIdleConnections: 1})
	if err := db.Connect(); err != nil {
		t.Fatal(err)
	}
	defer db.DB.Close()
	goose.SetBaseFS(embedMigrations)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(db.DB.DB, "sql", 20260408000000); err != nil {
		t.Fatal(err)
	}
	_, err := db.DB.Exec(`insert into zettel(id,title,path,type,content,slug)
 values ('a','Example','one.md','fleet','obsoleteword','example'),
 ('b','Target','two.md','permanent','target','target');
 update zettel set content='replacement #Legacy [[target|alias]]' where id='a';
 drop trigger zettel_updated_timestamp;
 update zettel set updated_at='2024-01-01T00:00:00.000Z';
 insert into history(zettel_id) values('a');
 create trigger zettel_updated_timestamp after update on zettel begin
  update zettel set updated_at = strftime('%Y-%m-%dT%H:%M:%fZ') where id = old.id;
 end;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Up(db.DB.DB); err != nil {
		t.Fatal(err)
	}
	zr := repository.NewZettelRepository(db, cfg)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err = zr.Backfill(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := zr.Filter(ctx, "replacement", "legacy", "fleet"); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if got, err := zr.Filter(ctx, "obsoleteword", "", ""); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	history, err := zr.History(ctx)
	if err != nil || len(history) != 1 || history[0].ID != "a" {
		t.Fatal(history, err)
	}
	if y := history[0].UpdatedAt.T.Year(); y != 2024 {
		t.Fatal("upgrade marked an old note as just modified", y)
	}
	z := history[0]
	if err = zr.Get(ctx, z); err != nil || len(z.Links) != 1 || z.Links[0].ID != "b" {
		t.Fatal(z, err)
	}
}

// Each branch shipped migrations absent from the other. Exercise both
// starting points using only the files that branch had available.
func TestUpgradeFromDivergedBranches(t *testing.T) {
	for _, from := range []string{"remote", "local"} {
		t.Run(from, func(t *testing.T) {
			cfg := config.NewWithPath(t.TempDir())
			db := database.NewDatabase(database.NewDatabaseOptions{URL: cfg.DatabaseURL, MaxOpenConnections: 1, MaxIdleConnections: 1})
			if err := db.Connect(); err != nil {
				t.Fatal(err)
			}
			defer db.DB.Close()
			files := fstest.MapFS{}
			paths, err := fs.Glob(embedMigrations, "sql/*.sql")
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range paths {
				if path >= "sql/20261213000004" || (from == "remote" && path >= "sql/20261213") || (from == "local" && path == "sql/20260717000000_enforce_unique_slug.sql") {
					continue
				}
				data, err := embedMigrations.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				files[path] = &fstest.MapFile{Data: data}
			}
			goose.SetBaseFS(files)
			defer goose.SetBaseFS(embedMigrations)
			if err = goose.SetDialect("sqlite3"); err != nil {
				t.Fatal(err)
			}
			if err = goose.Up(db.DB.DB, "sql"); err != nil {
				t.Fatal(err)
			}
			second := "topic-2"
			if from == "local" {
				second = "topic"
			}
			_, err = db.DB.Exec("insert into zettel(id,title,path,type,content,slug) values ('a','Topic','a.md','fleet','# Topic','topic'), ('b','Topic','b.md','fleet','# Topic',?), ('c','Ref','c.md','fleet','# Ref [[topic]] #test','ref')", second)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			zr := repository.NewZettelRepository(db, cfg)
			for i := 0; i < 2; i++ {
				if err = Up(db.DB.DB); err != nil {
					t.Fatal(err)
				}
				if err = zr.Backfill(ctx); err != nil {
					t.Fatal(err)
				}
			}
			var n int
			if err = db.DB.Get(&n, "select count(distinct slug) from zettel where link_slug='topic'"); err != nil || n != 2 {
				t.Fatal(n, err)
			}
			if got, err := zr.Filter(ctx, "ref(", "test", ""); err != nil || len(got) != 1 {
				t.Fatal(got, err)
			}
			ref := &model.Zettel{ID: "c"}
			if err = zr.Get(ctx, ref); err != nil || len(ref.Links) != 0 {
				t.Fatal("ambiguous link after upgrade", err, ref.Links)
			}
		})
	}
}
