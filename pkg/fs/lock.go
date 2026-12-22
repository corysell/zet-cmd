package fs

import (
	"errors"
	"os"
)

// ErrLocked means another process holds the lock.
var ErrLocked = errors.New("locked by another process")

// Lock takes an exclusive lock on path without waiting. The operating system
// drops it when the process exits, however that happens, so a crash or a
// closed terminal cannot leave a stale lock. A leftover file is harmless.
func Lock(path string) (unlock func(), err error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, DefaultPerms)
		if err != nil {
			return nil, err
		}
		if err := lockFile(f); err != nil {
			f.Close()
			return nil, err
		}
		// The previous owner may have removed the file between our open and
		// lock. Then we locked a file nobody else can see, so start over.
		held, err1 := f.Stat()
		current, err2 := os.Stat(path)
		if err1 == nil && err2 == nil && os.SameFile(held, current) {
			return func() { release(f, path) }, nil
		}
		f.Close()
		if err1 != nil || (err2 != nil && !errors.Is(err2, os.ErrNotExist)) {
			return nil, errors.Join(err1, err2)
		}
	}
}
