package fs

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestMain doubles as a process that takes a lock and waits to be killed.
func TestMain(m *testing.M) {
	if path := os.Getenv("ZET_TEST_HOLD_LOCK"); path != "" {
		if _, err := Lock(path); err != nil {
			os.Exit(1)
		}
		os.Stdout.WriteString("locked\n")
		select {}
	}
	os.Exit(m.Run())
}

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	// Left behind by an older version that crashed.
	if err := os.WriteFile(path, []byte("999999"), 0600); err != nil {
		t.Fatal(err)
	}
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal("stale file treated as a lock:", err)
	}
	if _, err := Lock(path); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	unlock()
	if Exists(path) {
		t.Fatal("lock file left behind")
	}
	if unlock, err = Lock(path); err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestLockReleasedWhenKilled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "ZET_TEST_HOLD_LOCK="+path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path); !errors.Is(err, ErrLocked) {
		t.Error("lock not seen by another process:", err)
	}
	cmd.Process.Kill()
	cmd.Wait()
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal("lock outlived its process:", err)
	}
	unlock()
}

func TestCanonical(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fleet")
	if err := Mkdir(root); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "note.md")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(filepath.Dir(root), "FLEET", "NOTE.md")
	if Exists(upper) { // a case-insensitive filesystem
		if got := Canonical(upper, root); got != file {
			t.Fatal(got)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err == nil { // Windows needs a privilege
		if got := Canonical(filepath.Join(link, "note.md"), root); got != file {
			t.Fatal(got)
		}
	}
	for _, path := range []string{filepath.Join(root, "missing.md"), filepath.Join(filepath.Dir(root), "other.md")} {
		if got := Canonical(path, root); got != path {
			t.Fatal(got)
		}
	}
}

func TestPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	if err := os.WriteFile(path, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Private(path); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "data" {
		t.Fatal("content changed", err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatal(info.Mode(), err)
	}
}
