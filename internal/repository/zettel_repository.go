package repository

import (
	"context"
	"database/sql"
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
	// The Go-side default mirrors the column default; an explicit value (e.g.
	// parsed from a created: metadata line) survives index rebuilds. Note:
	// strftime defaults can't be used in these named queries — sqlx misparses
	// the ':' inside the format string as a bind parameter.
	if z.CreatedAt.T.IsZero() {
		z.CreatedAt = model.Time{T: time.Now()}
	}

	// Slugs are unique (idx_zettel_slug); suffix -2, -3, … on collision so a
	// second note with the same title cannot break wikilink resolution.
	uniq, err := zr.uniqueSlug(ctx, z.Slug, z.ID, nil)
	if err != nil {
		return err
	}
	z.Slug = uniq

	// New-note inserts use "on conflict do nothing" + retry so that two concurrent
	// zet processes started in the same second cannot overwrite each other.
	if autoID {
		for attempts := 0; attempts < 20; attempts++ {
			z.ID = isosec()
			if autoPath {
				z.Path = filepath.Join(zr.config.FleetRoot, z.ID+".md")
			}

			rows, err := zr.DB.DB.NamedQueryContext(ctx, `
			insert into zettel (id, title, slug, content, type, path, created_at)
			values (:id, :title, :slug, :content, :type, :path, :created_at)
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

	// created_at is only set on first insert — for existing rows the stored
	// value stays authoritative.
	query := `
	insert into zettel (id, title, slug, content, type, path, created_at)
	values (:id, :title, :slug, :content, :type, :path, :created_at)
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
	if len(zettels) == 0 {
		return nil
	}
	taken := make(map[string]string, len(zettels)) // slug → id, within this batch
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
		if z.CreatedAt.T.IsZero() {
			z.CreatedAt = model.Time{T: time.Now()}
		}
		uniq, err := zr.uniqueSlug(ctx, z.Slug, z.ID, taken)
		if err != nil {
			return err
		}
		z.Slug = uniq
		taken[uniq] = z.ID
	}

	_, err := zr.DB.DB.NamedExecContext(ctx, `
	insert into zettel (id, title, slug, content, type, path, created_at)
	values (:id, :title, :slug, :content, :type, :path, :created_at)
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
	order by h.updated_at desc, h.rowid desc limit 1`)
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
	escaped := ftsEscape(query)
	if escaped == "" {
		return nil, nil
	}
	var zettels []*model.Zettel
	err := zr.DB.DB.SelectContext(ctx, &zettels, `
	select z.id, z.title, z.slug, z.content, z.type, z.path, z.created_at, z.updated_at
	from zettel z
	join zettel_fts zf on (zf.rowid = z.rowid)
	where zettel_fts match ?
	order by rank`, escaped)
	return zettels, err
}

// ftsEscape quotes each term so user input is matched literally instead of
// being parsed as FTS5 query syntax — `foo(` or `"bar` would otherwise be a
// syntax error. Porter stemming still applies inside quoted phrases.
func ftsEscape(query string) string {
	terms := strings.Fields(query)
	for i, t := range terms {
		terms[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return strings.Join(terms, " ")
}

// uniqueSlug returns base or the first base-N suffix not used by any other
// zettel. taken maps slugs claimed earlier in the same batch to their zettel
// id (nil for single saves); id is the caller's own zettel so an unchanged
// slug is never treated as a conflict with itself.
func (zr *zettelRepository) uniqueSlug(ctx context.Context, base, id string, taken map[string]string) (string, error) {
	s := base
	for i := 2; ; i++ {
		if owner, inBatch := taken[s]; !inBatch || owner == id {
			var existing string
			err := zr.DB.DB.GetContext(ctx, &existing, `select id from zettel where slug = ?`, s)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && existing == id && id != "") {
				return s, nil
			}
			if err != nil {
				return "", err
			}
		}
		s = fmt.Sprintf("%s-%d", base, i)
	}
}

func (zr *zettelRepository) Reset(ctx context.Context) error {
	_, err := zr.DB.DB.ExecContext(ctx, `delete from zettel`)
	return err
}

func emptyContent(title string) string {
	now := time.Now().Format(model.MetaTimeLayout)
	return fmt.Sprintf("# %s\n\n\n\ncreated: %s\nmodified: %s\ntags:\n\n", title, now, now)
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
