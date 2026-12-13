package fs

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// GitCommit only touches files from this operation, preserving unrelated staged work.
// Explicit push uses all managed Markdown files. Never inherit a parent repository.
func GitCommit(dir, message string, paths ...string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	var specs []string
	if len(paths) == 0 {
		specs = []string{":(glob)fleet/*.md", ":(glob)permanent/*.md", "todo.md"}
	} else {
		for _, p := range paths {
			rel, err := filepath.Rel(dir, p)
			if err != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("invalid Git path %s", p)
			}
			specs = append(specs, ":(literal)"+filepath.ToSlash(rel))
		}
	}
	// Only pass changed files to add. A moved or deleted file may never have been tracked.
	out, err := git(dir, append([]string{"status", "--porcelain=v1", "-z", "--no-renames", "-uall", "--"}, specs...)...)
	if err != nil {
		return err
	}
	var changed []string
	for _, entry := range strings.Split(string(out), "\x00") {
		if len(entry) > 3 {
			changed = append(changed, ":(literal)"+entry[3:])
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if _, err = git(dir, append([]string{"add", "-A", "--"}, changed...)...); err != nil {
		return err
	}
	out, err = git(dir, append([]string{"diff", "--cached", "--name-only", "--"}, changed...)...)
	if err != nil || len(out) == 0 {
		return err
	}
	_, err = git(dir, append([]string{"commit", "--only", "-m", message, "--"}, changed...)...)
	return err
}

func CheckPush(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("notes repository: %w", err)
	}
	tracked, err := git(dir, "ls-files", "--", ".zet.db", ".zet.db-wal", ".zet.db-shm", ".zet.db-journal")
	if err != nil {
		return err
	}
	if len(tracked) > 0 {
		return fmt.Errorf("SQLite files tracked in Git, untrack them before pushing: %s", tracked)
	}
	return nil
}
