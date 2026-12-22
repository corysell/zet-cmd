package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corysell/zet-cmd/pkg/fs"
)

// Config holds the resolved paths for the zettelkasten: root, fleet, permanent,
// database, and todo file locations.
type Config struct {
	Root          string
	FleetRoot     string
	PermanentRoot string
	JournalRoot   string
	DatabasePath  string
	DatabaseURL   string
	TodoFile      string
}

// New builds a Config from the ZET_PATH environment variable.
// If ZET_PATH is not set, defaults to ~/zet.
// The database lives inside the repo as .zet.db. Nothing is created on disk
// until Create is called.
func New() *Config {
	root := os.Getenv("ZET_PATH")

	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			panic(fmt.Sprintf("zet: cannot determine home directory: %v", err))
		}
		root = filepath.Join(home, "zet")
	}

	cfg := resolve(root)
	if journal := os.Getenv("ZET_JOURNAL_PATH"); journal != "" {
		path, err := filepath.Abs(journal)
		if err != nil {
			panic(err)
		}
		cfg.JournalRoot = path
	}
	return cfg
}

// NewWithPath builds a Config with an explicit root path and creates its
// directories. Intended for use in tests where ZET_PATH should not be consulted.
func NewWithPath(root string) *Config {
	cfg := resolve(root)
	if err := cfg.Create(); err != nil {
		panic(fmt.Sprintf("zet: %v", err))
	}
	return cfg
}

func resolve(root string) *Config {
	root, err := filepath.Abs(root)
	if err != nil {
		panic(err)
	}
	db := filepath.Join(root, ".zet.db")
	return &Config{
		Root:          root,
		FleetRoot:     filepath.Join(root, "fleet"),
		PermanentRoot: filepath.Join(root, "permanent"),
		JournalRoot:   filepath.Join(root, "journal"),
		DatabasePath:  db,
		// SQLite reads this as a URI, where these three are special.
		DatabaseURL: "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(db),
		TodoFile:    filepath.Join(root, "todo.md"),
	}
}

// Create makes the note directories and a database file only its owner can
// read, since the index holds the full text of every note. SQLite gives its
// -wal and -shm files the same permissions.
func (c *Config) Create() error {
	for _, dir := range []string{c.Root, c.FleetRoot, c.PermanentRoot} {
		if err := fs.Mkdir(dir); err != nil {
			return fmt.Errorf("cannot create directories: %w", err)
		}
	}
	if err := fs.Private(c.DatabasePath); err != nil {
		return fmt.Errorf("cannot create database: %w", err)
	}
	return nil
}
