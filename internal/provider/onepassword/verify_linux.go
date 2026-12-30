//go:build cgo

package onepassword

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// verify checks that only root could have put the library there, as a package manager
// does. Linux libraries are not signed, so this is the most that can be known.
func verify(path string) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSignature, err)
	}

	// Links on the way to the file matter as much as the file.
	for _, part := range []string{path, real} {
		for {
			info, err := os.Lstat(part)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrSignature, err)
			}

			owner, known := info.Sys().(*syscall.Stat_t)
			link := info.Mode()&os.ModeSymlink != 0 // its own permissions mean nothing

			if !known || owner.Uid != 0 || (!link && info.Mode().Perm()&0o022 != 0) {
				return fmt.Errorf("%w: users other than root can change %s", ErrSignature, part)
			}

			if part == filepath.Dir(part) {
				break
			}

			part = filepath.Dir(part)
		}
	}

	return nil
}
