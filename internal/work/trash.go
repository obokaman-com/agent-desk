package work

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Where a path is put aside: next to it.
func trashOf(path string) string {
	return filepath.Join(filepath.Dir(path), ".trash-"+filepath.Base(path)+"-")
}

// PutAside takes a path out of the way and out of the reach of any session. DestroyTrash deletes it.
func PutAside(path string) error { return putAside(path, rename) }

func putAside(path string, rename func(from, to string) error) error {
	err := rename(path, trashOf(path)+newID())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func newID() string {
	id := make([]byte, 6)
	_, _ = rand.Read(id) // it never fails
	return fmt.Sprintf("%x", id)
}

// DestroyTrash deletes all that was put aside from a path, also by an engine that fell while it was deleting it.
func DestroyTrash(path string) error {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		trash := filepath.Join(filepath.Dir(path), e.Name())
		if !strings.HasPrefix(trash, trashOf(path)) {
			continue
		}
		if err := makeWritable(trash); err != nil {
			return err
		}
		if err := os.RemoveAll(trash); err != nil {
			return err
		}
	}
	return nil
}

// A folder that only can be read would stop its deletion. Links are not followed.
func makeWritable(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return err
	}
	if info.Mode()&0o700 != 0o700 {
		if err := os.Chmod(path, info.Mode()|0o700); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(path)
	for _, e := range entries {
		if err == nil && e.IsDir() {
			err = makeWritable(filepath.Join(path, e.Name()))
		}
	}
	return err
}
