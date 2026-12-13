package fs

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// A nil Before means create exclusively. A nil After means remove.
type Change struct {
	Path          string
	Before, After []byte
}

// Apply checks each original just before replacing it. If a later write or
// indexing fails, restore earlier files unless another editor changed them.
func Apply(changes []Change, index func() error) (err error) {
	applied := 0
	defer func() {
		if err == nil {
			return
		}
		for i := applied - 1; i >= 0; i-- {
			c := changes[i]
			if undo := (Change{c.Path, c.After, c.Before}).write(); undo != nil {
				err = errors.Join(err, fmt.Errorf("restore %s: %w", c.Path, undo))
			}
		}
	}()
	for _, c := range changes {
		if err = c.write(); err != nil {
			return err
		}
		applied++
	}
	return index()
}

func (c Change) write() error {
	if c.Before == nil {
		return WriteNew(c.Path, c.After)
	}
	info, err := os.Lstat(c.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", c.Path)
	}
	data, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, c.Before) {
		return fmt.Errorf("%s changed since it was read, please retry", c.Path)
	}
	if c.After == nil {
		return os.Remove(c.Path)
	}
	return replace(c.Path, c.After, info.Mode().Perm())
}

func replace(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".zet-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func WriteNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
