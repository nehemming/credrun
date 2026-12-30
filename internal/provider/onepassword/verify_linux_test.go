//go:build cgo

package onepassword

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVerify(t *testing.T) {
	// Every Linux has this, installed by root.
	if err := verify("/etc/passwd"); err != nil {
		t.Error(err)
	}

	// The test's directory is inside /tmp, which every user can write to.
	open := filepath.Join(t.TempDir(), "library")
	link := filepath.Join(t.TempDir(), "link")

	if err := errors.Join(os.WriteFile(open, nil, 0o600), os.Symlink("/etc/passwd", link)); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{open, link, "/no/such/file"} {
		if err := verify(path); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: got %v", path, err)
		}
	}
}
