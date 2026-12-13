package todo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "todo.md")
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("freeform note\n")
	if _, err := Parse(path); err == nil {
		t.Fatal("unsupported line silently discarded")
	}
	original := "Things:\r\n  [ ] test\r\n"
	write(original)
	f, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Write(path); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatal("unchanged file was rewritten")
	}
	f.Projects[0].Items[0].State = Done
	write("Changed:\n")
	if err = f.Write(path); err == nil {
		t.Fatal("concurrent edit lost")
	}
}
