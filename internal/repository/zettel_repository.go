package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/pkg/database"
	"github.com/jmoiron/sqlx"
)

var (
	ErrZettelNotFound = errors.New("error: zettel not found")
	ErrNoZettel       = errors.New("error: no zettel provided")
	ErrAmbiguousSlug  = errors.New("error: slug matches multiple zettels")
	ErrIDCollision    = errors.New("error: could not generate unique id")
)

// ZettelRepository defines all database operations for managing zettels,
// links, and history.
type ZettelRepository interface {
	Backfill(context.Context) error
	Tags(context.Context) ([]TagCount, error)
	Filter(ctx context.Context, query, tag, kind string) ([]*model.Zettel, error)
	Index(ctx context.Context, notes []*model.Zettel, full bool, opened string) error
	Get(ctx context.Context, zettel *model.Zettel) error
	History(ctx context.Context) ([]*model.Zettel, error)
	RecordJournalVisit(ctx context.Context, key string) error
	RecentVisits(ctx context.Context, includeNotes bool) ([]Visit, error)
	ListFleet(ctx context.Context) ([]*model.Zettel, error)
	ListTodo(ctx context.Context) ([]*model.Zettel, error)
	ListAll(ctx context.Context) ([]*model.Zettel, error)
	Backlinks(ctx context.Context, zet *model.Zettel) ([]*model.Zettel, error)
	Config() *config.Config
}

type zettelRepository struct {
	config *config.Config
	DB     *database.Database
}

// NewZettelRepository creates a repository backed by the given database.
func NewZettelRepository(db *database.Database, config *config.Config) ZettelRepository {
	return &zettelRepository{config: config, DB: db}
}

func (zr *zettelRepository) Config() *config.Config { return zr.config }

func (zr *zettelRepository) Get(c context.Context, zettel *model.Zettel) error {
	ctx, cancel := context.WithTimeout(c, 5*time.Second)
	defer cancel()

	var query string
	lookupBySlug := false
	if zettel.ID != "" {
		query = `select * from zettel where id = :id`
	} else if zettel.Path != "" {
		query = `select * from zettel where path = :path`
	} else if zettel.Slug != "" {
		query = `select * from zettel where link_slug = :slug`
		lookupBySlug = true
	} else {
		return ErrNoZettel
	}

	rows, err := zr.DB.DB.NamedQueryContext(ctx, query, zettel)
	if err != nil {
		return err
	}
	if rows.Next() {
		if err := rows.StructScan(zettel); err != nil {
			_ = rows.Close()
			return err
		}
		if lookupBySlug && rows.Next() {
			_ = rows.Close()
			return ErrAmbiguousSlug
		}
	} else {
		_ = rows.Close()
		return ErrZettelNotFound
	}
	if err := rows.Close(); err != nil {
		return err
	}

	var links []*model.Zettel
	err = zr.DB.DB.SelectContext(ctx, &links, `
		select z2.* from link l
		join zettel z2 on l.link_id = z2.id
		where l.zettel_id = ?`, zettel.ID)
	if err != nil {
		return err
	}
	zettel.Links = links
	return nil
}

func (zr *zettelRepository) History(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels, `
	select z.*,h.updated_at as visited_at from zettel as z
	inner join history as h on z.id = h.zettel_id
	-- rowid breaks ties when several notes are opened in the same millisecond
	order by h.updated_at desc, h.rowid desc limit 50`)
	return zettels, err
}

func (zr *zettelRepository) ListFleet(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels,
		`select * from zettel where type = 'fleet' order by updated_at desc`)
	return zettels, err
}

func (zr *zettelRepository) ListTodo(ctx context.Context) ([]*model.Zettel, error) {
	return zr.Filter(ctx, "", "todo", "")
}

func (zr *zettelRepository) ListAll(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels,
		`select * from zettel where type in ('fleet','permanent') order by updated_at desc`)
	return zettels, err
}

func (zr *zettelRepository) Backlinks(ctx context.Context, zet *model.Zettel) ([]*model.Zettel, error) {
	var query string
	if zet.Path != "" {
		query = `select z.* from zettel z join link l on z.id = l.zettel_id
			where l.link_id = (select id from zettel where path = :path)`
	} else {
		query = `select z.* from zettel z join link l on z.id = l.zettel_id
			where l.link_id = :id`
	}
	rows, err := zr.DB.DB.NamedQueryContext(ctx, query, zet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var zettels []*model.Zettel
	for rows.Next() {
		z := &model.Zettel{}
		if err := rows.StructScan(z); err != nil {
			return nil, err
		}
		zettels = append(zettels, z)
	}
	return zettels, rows.Err()
}

// uniqueSlug returns base or the first base-N suffix not used by any other
// zettel. id is the caller's own zettel, so an unchanged slug is never treated
// as a conflict with itself.
func uniqueSlug(ctx context.Context, db sqlx.QueryerContext, base, id string) (string, error) {
	s := base
	for i := 2; ; i++ {
		var existing string
		err := sqlx.GetContext(ctx, db, &existing, `select id from zettel where slug = ?`, s)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && existing == id) {
			return s, nil
		}
		if err != nil {
			return "", err
		}
		s = fmt.Sprintf("%s-%d", base, i)
	}
}
