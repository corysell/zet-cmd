package sqltest

import (
	"testing"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/migrate"
	"github.com/corysell/zet-cmd/pkg/database"
)

// CreateDatabase creates a test database and runs all migrations automatically.
func CreateDatabase(t *testing.T, cfg *config.Config) *database.Database {
	t.Helper()

	db := database.NewDatabase(database.NewDatabaseOptions{
		URL:                cfg.DatabaseURL,
		MaxOpenConnections: 1,
		MaxIdleConnections: 1,
	})

	if err := db.Connect(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.DB.Close() })
	if err := migrate.Up(db.DB.DB); err != nil {
		t.Fatal(err)
	}

	return db
}
