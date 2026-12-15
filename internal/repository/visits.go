package repository

import (
	"context"

	"github.com/corysell/zet-cmd/internal/model"
)

// Visit identifies either an indexed note or a journal file by an opaque key.
type Visit struct {
	ID        string
	Journal   bool
	VisitedAt model.Time `db:"visited_at"`
}

func (zr *zettelRepository) RecordJournalVisit(ctx context.Context, key string) error {
	_, err := zr.DB.DB.ExecContext(ctx, "insert or replace into journal_history(rowid,file_key) values("+nextVisit+",?)", key)
	return err
}

// Keep notes and journal visits separate unless combined history was requested.
// The caller filters missing files and other journal roots before limiting results.
func (zr *zettelRepository) RecentVisits(ctx context.Context, includeNotes bool) ([]Visit, error) {
	var visits []Visit
	err := zr.DB.DB.SelectContext(ctx, &visits, `
 select id,journal,updated_at as visited_at from (
   select file_key as id,1 as journal,updated_at,rowid as seq from journal_history
   union all
   select zettel_id,0,updated_at,rowid from history where ?
 ) order by updated_at desc,seq desc`, includeNotes)
	return visits, err
}
