package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/corysell/zet-cmd/pkg/fs"
)

// Config holds the resolved paths for the zettelkasten: root, fleet, permanent,
// database, and todo file locations.
type Config struct {
	Root          string
	FleetRoot     string
	PermanentRoot string
	JournalRoot   string
	DatabaseURL   string
	TodoFile      string
}

// New builds a Config from the ZET_PATH environment variable.
// If ZET_PATH is not set, defaults to ~/zet.
// The database lives inside the repo as .zet.db.
func New() *Config {
	root := os.Getenv("ZET_PATH")

	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			panic(fmt.Sprintf("zet: cannot determine home directory: %v", err))
		}
		root = filepath.Join(home, "zet")
	}

	cfg := NewWithPath(root)
	if journal := os.Getenv("ZET_JOURNAL_PATH"); journal != "" {
		path, err := filepath.Abs(journal)
		if err != nil {
			panic(err)
		}
		cfg.JournalRoot = path
	}
	return cfg
}

// NewWithPath builds a Config with an explicit root path.
// Intended for use in tests where ZET_PATH should not be consulted.
func NewWithPath(root string) *Config {
	root, err := filepath.Abs(root)
	if err != nil {
		panic(err)
	}
	cfg := &Config{
		Root:          root,
		FleetRoot:     filepath.Join(root, "fleet"),
		PermanentRoot: filepath.Join(root, "permanent"),
		JournalRoot:   filepath.Join(root, "journal"),
		DatabaseURL:   fmt.Sprintf("file:%s", filepath.Join(root, ".zet.db")),
		TodoFile:      filepath.Join(root, "todo.md"),
	}
	if err := cfg.createDirs(); err != nil {
		panic(fmt.Sprintf("zet: cannot create directories: %v", err))
	}
	return cfg
}

func (c *Config) createDirs() error {
	for _, dir := range []string{c.Root, c.FleetRoot, c.PermanentRoot} {
		if err := fs.Mkdir(dir); err != nil {
			return err
		}
	}
	return nil
}
