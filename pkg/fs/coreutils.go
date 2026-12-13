package fs

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultPerms is the default file permission mode. Notes are personal data,
// so files are owner-only.
const DefaultPerms = 0600

// DefaultDirPerms is the default directory permission mode.
const DefaultDirPerms = 0700

// Create creates an empty file at path.
func Create(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// Read returns the entire contents of a file as a string.
func Read(filePath string) (string, error) {
	b, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ReadLines returns each line of a file as a string slice.
func ReadLines(filePath string) ([]string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}

// Write creates or overwrites a file with the given text.
func Write(path string, text string) error {
	f, err := os.OpenFile(path, os.O_TRUNC|os.O_CREATE|os.O_WRONLY, DefaultPerms)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		return err
	}
	return f.Close()
}

// Mkdir creates a directory and all parents.
func Mkdir(path string) error {
	return os.MkdirAll(path, DefaultDirPerms)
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

// Remove deletes a single file.
func Remove(path string) error { return os.Remove(path) }

// RemoveAll deletes a path and all children.
func RemoveAll(path string) error { return os.RemoveAll(path) }

// Exists returns true if the path exists on disk.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// InsertLine appends a line to the end of a file.
func InsertLine(path, newLine string) error {
	lines, err := ReadLines(path)
	if err != nil {
		return err
	}
	content := strings.Join(lines, "\n") + "\n" + newLine + "\n"
	return os.WriteFile(path, []byte(content), DefaultPerms)
}

// InsertLineAtIndex inserts a line at the given zero-based line index.
func InsertLineAtIndex(path, newLine string, index int) error {
	lines, err := ReadLines(path)
	if err != nil {
		return err
	}
	var content string
	for i, line := range lines {
		if i == index {
			content += newLine + "\n"
		}
		content += line + "\n"
	}
	return os.WriteFile(path, []byte(content), DefaultPerms)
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

// Open opens a path with the OS default application.
// Uses 'open' on macOS, 'xdg-open' on Linux, 'start' on Windows.
func Open(path string) error {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("open", path)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	case "windows":
		// "start" is a cmd.exe builtin, not an executable.
		cmd := exec.Command("cmd", "/c", "start", "", path)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	default:
		cmd := exec.Command("xdg-open", path)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
}

// Move renames a file from oldPath to newPath.
func Move(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }
