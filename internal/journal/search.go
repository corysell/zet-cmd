package journal

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/corysell/zet/internal/model"
	_ "modernc.org/sqlite"
)

// Search only builds an FTS index for an explicit journal query. The index
// expires with this connection, even when journal storage is shared with notes.
func (s Store) Search(ctx context.Context, query, tag string) ([]*model.Zettel, error) {
	notes, err := s.Entries()
	if err != nil {
		return nil, err
	}
	if tag != "" {
		tag = strings.ToLower(strings.TrimPrefix(tag, "#"))
		notes = slices.DeleteFunc(notes, func(z *model.Zettel) bool { return !slices.Contains(z.Tags, tag) })
	}
	if query == "" || len(notes) == 0 {
		return notes, nil
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "create virtual table entries using fts5(content,tokenize='porter')"); err != nil {
		return nil, err
	}
	insert, err := db.PrepareContext(ctx, "insert into entries(rowid,content) values(?,?)")
	if err != nil {
		return nil, err
	}
	defer insert.Close()
	for i, z := range notes {
		if _, err = insert.ExecContext(ctx, i+1, model.WithoutID(z.Content)); err != nil {
			return nil, err
		}
	}
	const match = "select rowid from entries where entries match ? order by rank,rowid"
	rows, err := db.QueryContext(ctx, match, query)
	if err != nil && strings.Contains(err.Error(), "SQL logic error") {
		rows, err = db.QueryContext(ctx, match, "\""+strings.ReplaceAll(query, "\"", "\"\"")+"\"")
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []*model.Zettel
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		results = append(results, notes[n-1])
	}
	return results, rows.Err()
}
