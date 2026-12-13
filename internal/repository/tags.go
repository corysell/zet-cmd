package repository

import (
	"context"
	"strings"

	"github.com/corysell/zet/internal/model"
)

// Backfill only the existing SQLite cache. Upgrades never modify Markdown.
func (zr *zettelRepository) Backfill(ctx context.Context) error {
	var notes []*model.Zettel
	if err := zr.DB.DB.SelectContext(ctx, &notes, "select z.* from pending_parse p join zettel z on z.id=p.id"); err != nil {
		return err
	}
	if len(notes) == 0 {
		return nil
	}
	for _, z := range notes {
		z.ParseReferences()
	}
	return zr.Index(ctx, notes, false, "")
}

type TagCount struct {
	Name  string
	Count int
}

func (zr *zettelRepository) Tags(ctx context.Context) ([]TagCount, error) {
	var tags []TagCount
	err := zr.DB.DB.SelectContext(ctx, &tags, "select tag as name,count(*) as count from note_tag group by tag order by count desc,name")
	return tags, err
}

func (zr *zettelRepository) Filter(ctx context.Context, query, tag, kind string) ([]*model.Zettel, error) {
	var notes []*model.Zettel
	stmt := "select z.* from zettel z"
	var args []any
	if query != "" {
		stmt += " join zettel_fts on zettel_fts.rowid=z.rowid"
	}
	stmt += " where 1=1"
	if tag != "" {
		stmt += " and z.id in (select note_id from note_tag where tag=?)"
		args = append(args, strings.ToLower(strings.TrimPrefix(tag, "#")))
	}
	if kind != "" {
		stmt += " and z.type=?"
		args = append(args, kind)
	}
	if query != "" {
		stmt += " and zettel_fts match ? order by rank"
		args = append(args, query)
	} else {
		stmt += " order by z.updated_at desc"
	}
	err := zr.DB.DB.SelectContext(ctx, &notes, stmt, args...)
	if err != nil && query != "" && strings.Contains(err.Error(), "SQL logic error") {
		// Punctuation in ordinary text such as "ospf-cost" may be FTS syntax.
		args[len(args)-1] = "\"" + strings.ReplaceAll(query, "\"", "\"\"") + "\""
		err = zr.DB.DB.SelectContext(ctx, &notes, stmt, args...)
	}
	return notes, err
}
