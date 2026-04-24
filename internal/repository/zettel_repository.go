package repository

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gosimple/slug"
	"github.com/jmoiron/sqlx"
	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/internal/model"
	"github.com/corysell/zet/pkg/database"
)

var (
	idMu     sync.Mutex
	idSecond string
	idSeq    uint32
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
	Get(ctx context.Context, zettel *model.Zettel) error
	Save(ctx context.Context, zettel *model.Zettel) error
	SaveBulk(ctx context.Context, zettels ...*model.Zettel) error
	Link(ctx context.Context, zettel *model.Zettel, links []*model.Zettel) error
	LinkBulk(ctx context.Context, links ...*model.Link) error
	ReplaceLinks(ctx context.Context, zettel *model.Zettel, links []*model.Zettel) error
	RebuildLinks(ctx context.Context, links ...*model.Link) error
	ClearLinks(ctx context.Context) error
	ClearLinksFrom(ctx context.Context, zettel *model.Zettel) error
	Unlink(ctx context.Context, zettel *model.Zettel, links []*model.Zettel) error
	Remove(ctx context.Context, zettel *model.Zettel) error
	RemoveBulk(ctx context.Context, zettels ...*model.Zettel) error
	LastOpened(ctx context.Context, zettel *model.Zettel) error
	InsertHistory(ctx context.Context, zettel *model.Zettel) error
	History(ctx context.Context) ([]*model.Zettel, error)
	ListFleet(ctx context.Context) ([]*model.Zettel, error)
	ListPermanent(ctx context.Context) ([]*model.Zettel, error)
	ListTodo(ctx context.Context) ([]*model.Zettel, error)
	ListAll(ctx context.Context) ([]*model.Zettel, error)
	Backlinks(ctx context.Context, zet *model.Zettel) ([]*model.Zettel, error)
	Search(ctx context.Context, query string) ([]*model.Zettel, error)
	Reset(ctx context.Context) error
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
		query = `select * from zettel where slug = :slug`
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
	zettel.Lines = strings.Split(zettel.Content, "\n")
	return nil
}

func (zr *zettelRepository) Save(ctx context.Context, z *model.Zettel) error {
	autoID := z.ID == ""
	autoPath := z.Path == ""

	if z.Title == "" {
		return errors.New("title cannot be empty")
	}
	if z.Slug == "" {
		z.Slug = slug.Make(z.Title)
	}
	if z.Content == "" {
		z.Content = emptyContent(z.Title)
		z.Lines = strings.Split(z.Content, "\n")
	}
	if z.Type == "" {
		z.Type = "fleet"
	}
	if z.Path == "" {
		z.Path = filepath.Join(zr.config.FleetRoot, z.ID+".md")
	}

	// New-note inserts use "on conflict do nothing" + retry so that two concurrent
	// zet processes started in the same second cannot overwrite each other.
	if autoID {
		for attempts := 0; attempts < 20; attempts++ {
			z.ID = isosec()
			if autoPath {
				z.Path = filepath.Join(zr.config.FleetRoot, z.ID+".md")
			}

			rows, err := zr.DB.DB.NamedQueryContext(ctx, `
			insert into zettel (id, title, slug, content, type, path)
			values (:id, :title, :slug, :content, :type, :path)
			on conflict (id) do nothing
			returning id, title, slug, content, type, path, created_at, updated_at`, z)
			if err != nil {
				return err
			}
			if rows.Next() {
				err = rows.StructScan(z)
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
		}
		return ErrIDCollision
	}

	query := `
	insert into zettel (id, title, slug, content, type, path)
	values (:id, :title, :slug, :content, :type, :path)
	on conflict (id) do update set
		title = excluded.title, slug = excluded.slug,
		content = excluded.content, type = excluded.type, path = excluded.path
	returning id, title, slug, content, type, path, created_at, updated_at`

	rows, err := zr.DB.DB.NamedQueryContext(ctx, query, z)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		if err := rows.StructScan(z); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (zr *zettelRepository) SaveBulk(ctx context.Context, zettels ...*model.Zettel) error {
	for _, z := range zettels {
		if z.Title == "" {
			return errors.New("title cannot be empty")
		}
		if z.Slug == "" {
			z.Slug = slug.Make(z.Title)
		}
		if z.ID == "" {
			z.ID = isosec()
		}
		if z.Path == "" {
			z.Path = filepath.Join(zr.config.FleetRoot, z.ID+".md")
		}
		if z.Content == "" {
			z.Content = emptyContent(z.Title)
		}
		if z.Type == "" {
			z.Type = "fleet"
		}
	}

	_, err := zr.DB.DB.NamedExecContext(ctx, `
	insert into zettel (id, title, slug, content, type, path)
	values (:id, :title, :slug, :content, :type, :path)
	on conflict(id) do update set
		title = excluded.title, slug = excluded.slug,
		content = excluded.content, type = excluded.type, path = excluded.path
	where excluded.title    != zettel.title
	   or excluded.slug     != zettel.slug
	   or excluded.content  != zettel.content
	   or excluded.type     != zettel.type
	   or excluded.path     != zettel.path`,
		zettels)
	return err
}

func (zr *zettelRepository) Link(ctx context.Context, z1 *model.Zettel, zettels []*model.Zettel) error {
	links := make([]*model.Link, len(zettels))
	for i, z2 := range zettels {
		links[i] = &model.Link{From: z1.ID, To: z2.ID}
	}
	_, err := zr.DB.DB.NamedExecContext(ctx, `
	insert into link (zettel_id, link_id) values (:zettel_id, :link_id)
	on conflict (zettel_id, link_id) do nothing`, links)
	return err
}

func (zr *zettelRepository) LinkBulk(ctx context.Context, links ...*model.Link) error {
	_, err := zr.DB.DB.NamedExecContext(ctx, `
	insert into link (zettel_id, link_id) values (:zettel_id, :link_id)
	on conflict (zettel_id, link_id) do nothing`, links)
	return err
}

// ReplaceLinks atomically replaces all outgoing links for a single zettel.
// Either the delete+insert set commits together, or no link state is changed.
func (zr *zettelRepository) ReplaceLinks(ctx context.Context, zettel *model.Zettel, links []*model.Zettel) error {
	if zettel == nil || zettel.ID == "" {
		return ErrNoZettel
	}
	tx, err := zr.DB.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `delete from link where zettel_id = ?`, zettel.ID); err != nil {
		return err
	}
	if len(links) > 0 {
		linkRows := make([]*model.Link, len(links))
		for i, link := range links {
			linkRows[i] = &model.Link{From: zettel.ID, To: link.ID}
		}
		if _, err := tx.NamedExecContext(ctx, `
		insert into link (zettel_id, link_id) values (:zettel_id, :link_id)
		on conflict (zettel_id, link_id) do nothing`, linkRows); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RebuildLinks atomically replaces the entire link table.
func (zr *zettelRepository) RebuildLinks(ctx context.Context, links ...*model.Link) error {
	tx, err := zr.DB.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `delete from link`); err != nil {
		return err
	}
	if len(links) > 0 {
		if _, err := tx.NamedExecContext(ctx, `
		insert into link (zettel_id, link_id) values (:zettel_id, :link_id)
		on conflict (zettel_id, link_id) do nothing`, links); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (zr *zettelRepository) ClearLinks(ctx context.Context) error {
	_, err := zr.DB.DB.ExecContext(ctx, `delete from link`)
	return err
}

func (zr *zettelRepository) ClearLinksFrom(ctx context.Context, zettel *model.Zettel) error {
	if zettel == nil || zettel.ID == "" {
		return ErrNoZettel
	}
	_, err := zr.DB.DB.ExecContext(ctx, `delete from link where zettel_id = ?`, zettel.ID)
	return err
}

func (zr *zettelRepository) Unlink(ctx context.Context, z1 *model.Zettel, zettels []*model.Zettel) error {
	ids := make([]string, len(zettels))
	for i, z := range zettels {
		ids[i] = z.ID
	}
	query, args, err := sqlx.In(`delete from link where zettel_id = ? and link_id in (?)`, z1.ID, ids)
	if err != nil {
		return err
	}
	query = zr.DB.DB.Rebind(query)
	if _, err := zr.DB.DB.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return zr.DB.DB.SelectContext(ctx, &z1.Links, `
		select z2.* from link l join zettel z2 on l.link_id = z2.id where l.zettel_id = ?`, z1.ID)
}

func (zr *zettelRepository) Remove(ctx context.Context, zettel *model.Zettel) error {
	res, err := zr.DB.DB.NamedExecContext(ctx, `delete from zettel where id = :id`, zettel)
	if err != nil {
		return err
	}
	nr, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if nr == 0 {
		return ErrZettelNotFound
	}
	return nil
}

func (zr *zettelRepository) RemoveBulk(ctx context.Context, zettels ...*model.Zettel) error {
	ids := make([]string, len(zettels))
	for i, z := range zettels {
		ids[i] = z.ID
	}
	query, args, err := sqlx.In(`delete from zettel where id in (?)`, ids)
	if err != nil {
		return err
	}
	query = zr.DB.DB.Rebind(query)
	_, err = zr.DB.DB.ExecContext(ctx, query, args...)
	return err
}

func (zr *zettelRepository) LastOpened(ctx context.Context, zettel *model.Zettel) error {
	return zr.DB.DB.GetContext(ctx, zettel, `
	select z.* from history as h
	inner join zettel as z on h.zettel_id = z.id
	order by h.updated_at desc limit 1`)
}

func (zr *zettelRepository) InsertHistory(ctx context.Context, zet *model.Zettel) error {
	_, err := zr.DB.DB.ExecContext(ctx, `
	insert into history (zettel_id)
	values (?) on conflict (zettel_id) do update
	set updated_at = strftime('%Y-%m-%dT%H:%M:%fZ')`, zet.ID)
	return err
}

func (zr *zettelRepository) History(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels, `
	select z.* from zettel as z
	inner join history as h on z.id = h.zettel_id
	order by h.updated_at desc limit 50`)
	return zettels, err
}

func (zr *zettelRepository) ListFleet(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels,
		`select * from zettel where type = 'fleet' order by updated_at desc`)
	return zettels, err
}

func (zr *zettelRepository) ListPermanent(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels,
		`select * from zettel where type = 'permanent' order by updated_at desc`)
	return zettels, err
}

// ListTodo returns all notes whose content contains the literal string "#todo".
// Uses LIKE rather than FTS5 so the # character is matched exactly.
func (zr *zettelRepository) ListTodo(ctx context.Context) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels,
		`select * from zettel where content like '%#todo%' order by updated_at desc`)
	return zettels, err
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

func (zr *zettelRepository) Search(ctx context.Context, query string) ([]*model.Zettel, error) {
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels, `
	select z.id, z.title, z.slug, z.content, z.type, z.path, z.created_at, z.updated_at
	from zettel z
	join zettel_fts zf on (zf.rowid = z.rowid)
	where zettel_fts match ?
	order by rank`, query)
	return zettels, err
}

func (zr *zettelRepository) Reset(ctx context.Context) error {
	_, err := zr.DB.DB.ExecContext(ctx, `delete from zettel`)
	return err
}

func emptyContent(title string) string {
	return fmt.Sprintf("# %s\n\n\n\ntags:\n\n", title)
}

// isosec generates second-resolution IDs and appends a sequence suffix when
// multiple notes are created in the same second.
func isosec() string {
	nowSec := time.Now().UTC().Format("20060102150405")

	idMu.Lock()
	defer idMu.Unlock()

	if nowSec != idSecond {
		idSecond = nowSec
		idSeq = 0
		return nowSec
	}
	idSeq++
	return fmt.Sprintf("%s-%d", nowSec, idSeq)
}
