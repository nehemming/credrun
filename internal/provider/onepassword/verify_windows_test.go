package onepassword

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerify(t *testing.T) {
	unsigned := filepath.Join(t.TempDir(), "unsigned.dll")
	if err := os.WriteFile(unsigned, []byte("not signed"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{unsigned, `C:\no\such\file`} {
		if err := verify(path); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: got %v", path, err)
		}
	}

	// Microsoft signed this, so the signature is valid but is not 1Password's.
	err := verify(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
	if !errors.Is(err, ErrSignature) || !strings.Contains(err.Error(), "Microsoft") {
		t.Errorf("got %v", err)
	}
}

// TestVerifyGenuine uses the 1Password app if this computer has it.
func TestVerifyGenuine(t *testing.T) {
	library, err := installedLibrary()
	if err != nil {
		t.Skip("needs the 1Password app")
	}

	if err = verify(library); err != nil {
		t.Error(err)
	}
}
