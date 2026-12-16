package database

import (
	"context"
	"database/sql"
	"io"
	"log"
	"time"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite" // pure-Go SQLite, no CGO required
)

// Database wraps a sqlx.DB connection with configuration for pool sizing
// and lifetime limits. Uses pure-Go SQLite (modernc.org/sqlite).
type Database struct {
	DB                    *sqlx.DB
	url                   string
	maxOpenConnections    int
	maxIdleConnections    int
	connectionMaxLifetime time.Duration
	connectionMaxIdleTime time.Duration
	log                   *log.Logger
}

// NewDatabaseOptions configures a new Database connection.
type NewDatabaseOptions struct {
	URL                   string
	MaxOpenConnections    int
	MaxIdleConnections    int
	ConnectionMaxLifetime time.Duration
	ConnectionMaxIdleTime time.Duration
	Log                   *log.Logger
}

// NewDatabase creates a Database with the given options. Automatically enables
// WAL mode, busy timeout, and foreign keys via SQLite pragmas.
func NewDatabase(opts NewDatabaseOptions) *Database {
	if opts.Log == nil {
		opts.Log = log.New(io.Discard, "", 0)
	}

	// modernc.org/sqlite uses _pragma= style params, applied in order.
	// busy_timeout goes first so that switching to WAL on a fresh database
	// waits for another process instead of failing with SQLITE_BUSY.
	// _txlock=immediate makes every write transaction take the write lock at
	// BEGIN, where busy_timeout applies. With the default deferred mode a
	// transaction that reads and then writes fails at once with SQLITE_BUSY
	// when another process wrote in between, and busy_timeout never helps.
	opts.URL += "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_txlock=immediate"

	return &Database{
		url:                   opts.URL,
		maxOpenConnections:    opts.MaxOpenConnections,
		maxIdleConnections:    opts.MaxIdleConnections,
		connectionMaxLifetime: opts.ConnectionMaxLifetime,
		connectionMaxIdleTime: opts.ConnectionMaxIdleTime,
		log:                   opts.Log,
	}
}

// Connect opens the SQLite database and configures the connection pool.
func (d *Database) Connect() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var err error
	// modernc.org/sqlite registers as "sqlite", not "sqlite3"
	d.DB, err = sqlx.ConnectContext(ctx, "sqlite", d.url)
	if err != nil {
		return err
	}

	d.DB.SetMaxOpenConns(d.maxOpenConnections)
	d.DB.SetMaxIdleConns(d.maxIdleConnections)
	d.DB.SetConnMaxLifetime(d.connectionMaxLifetime)
	d.DB.SetConnMaxIdleTime(d.connectionMaxIdleTime)

	return nil
}

// Transaction wraps a sqlx.Tx for explicit commit/rollback control.
type Transaction struct {
	Tx *sqlx.Tx
}

// BeginTx starts a new database transaction.
func (d *Database) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Transaction, error) {
	tx, err := d.DB.BeginTxx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Transaction{Tx: tx}, nil
}

func (t *Transaction) Commit() error   { return t.Tx.Commit() }
func (t *Transaction) Rollback() error { return t.Tx.Rollback() }
