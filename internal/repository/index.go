package repository

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/gosimple/slug"
)

// Use one sequence for both histories so two visits in the same millisecond
// retain their true order, even when switching from notes to the journal.
const nextVisit = `(1 + max(
  coalesce((select max(rowid) from history),0),
  coalesce((select max(rowid) from journal_history),0)
))`

const recordHistory = `insert into history(rowid,zettel_id) values(` + nextVisit + `,?)
 on conflict(zettel_id) do update set updated_at=excluded.updated_at,rowid=excluded.rowid`

// Index reconciles a disk snapshot or individual saves in a single transaction.
// Upsert by ID to keep history, and resolve links only after removing stale rows.
func (zr *zettelRepository) Index(ctx context.Context, notes []*model.Zettel, full bool, opened string) error {
	tx, err := zr.DB.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	live := make(map[string]string, len(notes))
	for _, z := range notes {
		if prev, ok := live[z.ID]; ok {
			return fmt.Errorf("duplicate ID %q in %s and %s", z.ID, prev, z.Path)
		}
		live[z.ID] = z.Path
	}
	if full {
		// The snapshot in notes was taken before this transaction, so another
		// zet process may have created a note since. Its row is not in the
		// snapshot but its file exists; deleting it would drop the note from
		// the index (and its history by cascade) until the next sync. Only
		// delete rows whose file is gone, or whose path the snapshot now
		// assigns to a different ID. The write lock is held from BEGIN
		// (_txlock=immediate), so no other zet can add a row meanwhile.
		claimed := make(map[string]bool, len(notes))
		for _, z := range notes {
			claimed[z.Path] = true
		}
		var rows []struct {
			ID   string `db:"id"`
			Path string `db:"path"`
		}
		if err := tx.SelectContext(ctx, &rows, "select id, path from zettel"); err != nil {
			return err
		}
		for _, r := range rows {
			if _, ok := live[r.ID]; ok {
				continue
			}
			if !claimed[r.Path] && isFile(r.Path) {
				continue
			}
			if _, err := tx.ExecContext(ctx, "delete from zettel where id=?", r.ID); err != nil {
				return err
			}
		}
	}
	var oldSlug string
	single := !full && len(notes) == 1
	if single {
		if err = tx.GetContext(ctx, &oldSlug, "select coalesce((select link_slug from zettel where id=?), '')", notes[0].ID); err != nil {
			return err
		}
	}
	for _, z := range notes {
		z.LinkSlug = slug.Make(z.Title)
		z.Slug, err = uniqueSlug(ctx, tx, z.LinkSlug, z.ID)
		if err != nil {
			return err
		}
		z.Body = model.SearchText(z.Content)
		changed := z.UpdatedAt
		if changed.T.IsZero() {
			changed.T = time.Now()
		}
		_, err = tx.ExecContext(ctx, `insert into zettel(id,title,slug,link_slug,content,body,type,path,created_at,updated_at)
  values(?,?,?,?,?,?,?,?,coalesce(?,strftime('%Y-%m-%dT%H:%M:%fZ')),?) on conflict(id) do update set
  title=excluded.title,slug=excluded.slug,link_slug=excluded.link_slug,content=excluded.content,body=excluded.body,type=excluded.type,path=excluded.path,
  updated_at=case when (content,type) is (excluded.content,excluded.type) then updated_at else ? end
  where (title,slug,link_slug,content,body,type,path) is not
  (excluded.title,excluded.slug,excluded.link_slug,excluded.content,excluded.body,excluded.type,excluded.path)`,
			z.ID, z.Title, z.Slug, z.LinkSlug, z.Content, z.Body, z.Type, z.Path, z.CreatedAt, firstSeen(z, changed), changed)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "delete from note_ref where source=?", z.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "delete from pending_parse where id=?", z.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "delete from note_tag where note_id=?", z.ID); err != nil {
			return err
		}
		for _, tag := range z.Tags {
			if _, err = tx.ExecContext(ctx, "insert into note_tag values(?,?)", z.ID, tag); err != nil {
				return err
			}
		}
		for _, ref := range z.Links {
			if _, err = tx.ExecContext(ctx, "insert or ignore into note_ref values(?,?)", z.ID, ref.Slug); err != nil {
				return err
			}
		}
	}
	// A single save only changes edges from this note or to either of its slugs.
	var affected string
	var args []any
	if single {
		affected = " where zettel_id=? or zettel_id in (select source from note_ref where slug in (?,?))"
		args = []any{notes[0].ID, oldSlug, notes[0].LinkSlug}
	}
	if _, err = tx.ExecContext(ctx, "delete from link"+affected, args...); err != nil {
		return err
	}
	// Never pick an arbitrary target when two titles normalize to the same slug.
	resolve := `insert into link(zettel_id,link_id)
 select r.source,min(t.id) from note_ref r join zettel t on t.link_slug=r.slug`
	if single {
		resolve += " where r.source=? or r.source in (select source from note_ref where slug in (?,?))"
	}
	resolve += " group by r.source,r.slug having count(*)=1 and r.source<>min(t.id)"
	if _, err = tx.ExecContext(ctx, resolve, args...); err != nil {
		return err
	}
	if opened != "" {
		if _, err = tx.ExecContext(ctx, recordHistory, opened); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// firstSeen dates a note that is new to the index. A clone or a restored
// backup gives every file the same recent time, so prefer the modified: line,
// refined by the file's time when both fall in the same minute.
func firstSeen(z *model.Zettel, file model.Time) model.Time {
	if z.ModifiedAt.IsZero() || file.T.Truncate(time.Minute).Equal(z.ModifiedAt) {
		return file
	}
	return model.Time{T: z.ModifiedAt}
}

func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
