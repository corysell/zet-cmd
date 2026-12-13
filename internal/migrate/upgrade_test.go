package migrate

import (
	"context"
	"testing"

	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/internal/model"
	"github.com/corysell/zet/internal/repository"
	"github.com/corysell/zet/pkg/database"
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
 insert into history(zettel_id) values('a');`)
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
	if got, err := zr.Search(ctx, "obsoleteword"); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	z := &model.Zettel{}
	if err = zr.LastOpened(ctx, z); err != nil || z.ID != "a" {
		t.Fatal(z, err)
	}
	if err = zr.Get(ctx, z); err != nil || len(z.Links) != 1 || z.Links[0].ID != "b" {
		t.Fatal(z, err)
	}
}
