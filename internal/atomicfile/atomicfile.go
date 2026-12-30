// Package atomicfile replaces files so that a reader sees the old content or
// the new content, never part of either.
package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Write replaces the file at path with data, readable and writable by its owner
// only. It creates the directory if needed, and follows path if it is a symbolic
// link, so that a linked configuration file stays linked.
func Write(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}

	temp, err := os.CreateTemp(dir, ".credrun-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}

	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Close()); err == nil {
		err = os.Rename(temp.Name(), path)
	}

	if err != nil {
		return fmt.Errorf("write %s: %w", path, errors.Join(err, os.Remove(temp.Name())))
	}

	return nil
}
