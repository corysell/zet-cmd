package fs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Exec runs a shell command cross-platform.
// Uses sh on Unix/macOS, cmd on Windows.
func Exec(command string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Stdout = os.Stdout
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// Editor opens a file in the user's preferred editor.
// Checks $EDITOR first, then falls back to nvim → vim → nano.
// Executes the editor binary directly — no shell wrapper — works on Windows,
// macOS, and Linux without bash.
func Editor(path string) error {
	editor := os.Getenv("EDITOR")

	if editor == "" {
		for _, e := range []string{"nvim", "vim", "nano"} {
			if _, err := exec.LookPath(e); err == nil {
				editor = e
				break
			}
		}
	}

	if editor == "" {
		return errors.New("no editor found: set $EDITOR or install nvim/vim/nano")
	}

	// Support quoted paths and args, e.g.
	// "C:\Program Files\Neovim\bin\nvim.exe" -u NORC
	parts, err := splitCommand(editor)
	if err != nil {
		return fmt.Errorf("invalid $EDITOR value: %w", err)
	}
	args := append(parts[1:], path)

	cmd := exec.Command(parts[0], args...)
	cmd.Stdout = os.Stdout
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// GitCommit stages all changes in dir and commits with the given message.
// Silently does nothing if dir is not a git repo or git is not installed.
func GitCommit(dir, message string) {
	if err := exec.Command("git", "-C", dir, "add", ".").Run(); err != nil {
		return
	}
	exec.Command("git", "-C", dir, "commit", "-m", message).Run()
}

// splitCommand splits a command line into tokens, preserving quoted segments.
func splitCommand(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty command")
	}

	var (
		tokens  []string
		current strings.Builder
		quote   rune
	)

	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}

	for _, r := range s {
		if quote != 0 {
			switch r {
			case quote:
				quote = 0
			default:
				current.WriteRune(r)
			}
			continue
		}

		switch r {
		case '"', '\'':
			quote = r
		case ' ', '\t', '\n', '\r':
			flush()
		default:
			current.WriteRune(r)
		}
	}

	if quote != 0 {
		return nil, errors.New("unclosed quote")
	}
	flush()
	if len(tokens) == 0 {
		return nil, errors.New("empty command")
	}
	return tokens, nil
}
