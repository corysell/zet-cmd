package fs

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultPerms is the default file permission mode. Notes are personal data,
// so files are owner-only.
const DefaultPerms = 0600

// DefaultDirPerms is the default directory permission mode.
const DefaultDirPerms = 0700

// Mkdir creates a directory and all parents.
func Mkdir(path string) error {
	return os.MkdirAll(path, DefaultDirPerms)
}

// Private creates path if needed and makes it readable by its owner only.
// Windows has no such mode; there the file inherits the folder's permissions.
func Private(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, DefaultPerms)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil || runtime.GOOS == "windows" {
		return err
	}
	return os.Chmod(path, DefaultPerms)
}

// List returns regular Markdown files in a directory (non-recursive).
func List(dir string) ([]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, file := range files {
		if file.Type().IsRegular() && strings.EqualFold(filepath.Ext(file.Name()), ".md") {
			paths = append(paths, filepath.Join(dir, file.Name()))
		}
	}
	return paths, nil
}

// Exists returns true if the path exists on disk.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// SameDir reports whether two paths name one existing directory, even when
// they differ in case or go through a symlink.
func SameDir(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// Canonical returns path spelled the way the file is listed under root, which
// is how the index stores it. A path that is not directly inside root, or does
// not exist, is returned unchanged.
func Canonical(path, root string) string {
	info, err := os.Lstat(path)
	if err != nil || !SameDir(filepath.Dir(path), root) {
		return path
	}
	exact := filepath.Join(root, filepath.Base(path))
	entries, err := os.ReadDir(root)
	if err != nil {
		return exact
	}
	match := ""
	for _, e := range entries {
		if e.Name() == filepath.Base(path) {
			return exact
		}
		if strings.EqualFold(e.Name(), filepath.Base(path)) {
			if other, err := e.Info(); err == nil && os.SameFile(info, other) {
				match = filepath.Join(root, e.Name())
			}
		}
	}
	if match != "" {
		return match
	}
	return exact
}

// Input prints a prompt and reads a line from stdin.
func Input(prompt string) string {
	reader := bufio.NewReader(os.Stdin)
	fmt.Print(prompt)
	text, _ := reader.ReadString('\n')
	return text
}

// InputConfirm asks a yes/no question and returns true for "y" or "yes".
func InputConfirm(prompt string) bool {
	answer := Input(prompt + " (y/n): ")
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}
