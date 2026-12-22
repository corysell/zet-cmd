//go:build !windows

package fs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockFile(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrLocked
	}
	return err
}

// Remove the file while still holding the lock, so nobody can lock it between
// the two steps and lose it.
func release(f *os.File, path string) {
	os.Remove(path)
	f.Close()
}
