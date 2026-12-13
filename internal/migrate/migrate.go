package migrate

import (
	"database/sql"
	"embed"
	"io"
	"log"

	"github.com/pressly/goose/v3"
)

//go:embed sql/*.sql
var embedMigrations embed.FS

// Up runs all pending migrations. Called automatically at startup.
// Goose is idempotent — already-applied migrations are skipped.
func Up(db *sql.DB) error {
	goose.SetLogger(log.New(io.Discard, "", 0))
	goose.SetBaseFS(embedMigrations)

	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}

	// Local 0.4.1 indexes may predate the July unique-slug migration on main.
	return goose.Up(db, "sql", goose.WithAllowMissing())
}
