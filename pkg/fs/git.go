package fs

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func git(dir string, args ...string) ([]byte, error) { return gitInput(dir, nil, args...) }

func gitInput(dir string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	out, err := cmd.Output()
	if err != nil {
		// Some failures, such as conflicts, are explained on stdout.
		detail := strings.TrimSpace(stderr.String() + "\n" + string(out))
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, detail)
	}
	return out, nil
}

// statusBatch bounds the bytes of paths passed to one git status call. Windows
// limits a whole command line to 32K characters, and unlike add and commit,
// git status cannot read its paths from stdin.
const statusBatch = 16 << 10

// changedFiles returns the paths, relative to dir, that differ from HEAD.
func changedFiles(dir string, specs []string) ([]string, error) {
	var changed []string
	for len(specs) > 0 {
		n, size := 0, 0
		for n < len(specs) && (n == 0 || size+len(specs[n]) < statusBatch) {
			size += len(specs[n]) + 3 // a space and, on Windows, quotes
			n++
		}
		out, err := git(dir, append([]string{"status", "--porcelain=v1", "-z", "--no-renames", "-uall", "--"}, specs[:n]...)...)
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(string(out), "\x00") {
			if len(entry) > 3 {
				changed = append(changed, entry[3:])
			}
		}
		specs = specs[n:]
	}
	return changed, nil
}

func literalSpecs(paths []string) []byte {
	var b bytes.Buffer
	for _, p := range paths {
		b.WriteString(":(literal)" + p + "\x00")
	}
	return b.Bytes()
}

// GitCommit only touches files from this operation, preserving unrelated staged work.
// Explicit push uses all managed Markdown files. Never inherit a parent repository.
func GitCommit(dir, message string, paths ...string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := gitBusy(dir); err != nil {
		return fmt.Errorf("saved, but not committed: %w", err)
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
	changed, err := changedFiles(dir, specs)
	if err != nil || len(changed) == 0 {
		return err
	}
	const fromStdin, nul = "--pathspec-from-file=-", "--pathspec-file-nul"
	if _, err = gitInput(dir, literalSpecs(changed), "add", "-A", fromStdin, nul); err != nil {
		return err
	}
	// A file added and then deleted before any commit is now unknown to Git,
	// and naming it would fail the commit.
	out, err := git(dir, "diff", "--cached", "--name-only", "--no-renames", "-z")
	if err != nil {
		return err
	}
	staged := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		staged[p] = true
	}
	commit := changed[:0]
	for _, p := range changed {
		if staged[p] {
			commit = append(commit, p)
		}
	}
	if len(commit) == 0 {
		return nil
	}
	_, err = gitInput(dir, literalSpecs(commit), "commit", "--only", "-m", message, fromStdin, nul)
	return err
}

// gitBusy reports an unfinished rebase, merge or similar. A commit made then
// is not on the user's branch, and aborting the operation deletes its files.
func gitBusy(dir string) error {
	out, err := git(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	gitDir := strings.TrimSpace(string(out))
	for _, op := range []struct{ marker, name string }{
		{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, {"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"},
	} {
		if _, err := os.Stat(filepath.Join(gitDir, op.marker)); err == nil {
			return fmt.Errorf("a git %s is in progress in %s, finish or abort it first", op.name, dir)
		}
	}
	return nil
}

// CheckPush rejects repositories that are not safe to commit to and push.
func CheckPush(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("notes repository: %w", err)
	}
	if err := gitBusy(dir); err != nil {
		return err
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

// GitPull rebases onto the upstream branch. On a conflict it returns the
// repository to its state before the pull instead of leaving it mid-rebase.
// config holds extra "key=value" settings for this pull only.
func GitPull(dir string, config ...string) error {
	if err := gitBusy(dir); err != nil {
		return err
	}
	args := []string{"-C", dir}
	for _, c := range config {
		args = append(args, "-c", c)
	}
	cmd := exec.Command("git", append(args, "pull", "--rebase", "-q")...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if gitBusy(dir) == nil {
		return fmt.Errorf("git pull failed: %w", err)
	}
	conflicts, _ := git(dir, "diff", "--name-only", "--diff-filter=U")
	if _, abortErr := git(dir, "rebase", "--abort"); abortErr != nil {
		return errors.Join(fmt.Errorf("git pull stopped on a conflict: %w", err), abortErr)
	}
	return fmt.Errorf("the remote has conflicting changes to:\n  %s\nNothing was pushed, and your notes are as they were before the pull. "+
		"To resolve it, run \"git pull --rebase\" in %s, fix the conflicts, then run \"zet push\" again",
		strings.ReplaceAll(strings.TrimSpace(string(conflicts)), "\n", "\n  "), dir)
}
