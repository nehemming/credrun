//go:build cgo

package onepassword

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVerifyRefuses(t *testing.T) {
	unsigned := filepath.Join(t.TempDir(), "unsigned")
	if err := os.WriteFile(unsigned, []byte("not signed"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Apple signed /bin/ls, so its signature is valid but is not 1Password's.
	for _, path := range []string{unsigned, "/bin/ls", "/no/such/file"} {
		if err := verify(path); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: got %v", path, err)
		}
	}
}

// TestVerifyGenuine uses the 1Password app if this Mac has it. It reads the library's
// file, and does not contact the app.
func TestVerifyGenuine(t *testing.T) {
	library, err := installedLibrary()
	if err != nil {
		t.Skip("needs the 1Password app")
	}

	if err = verify(library); err != nil {
		t.Fatalf("the genuine library: %v", err)
	}

	data, err := os.ReadFile(library)
	if err != nil {
		t.Fatal(err)
	}

	changed := filepath.Join(t.TempDir(), "libop_sdk_ipc_client.dylib")

	// The same file elsewhere is still genuine. One changed byte is not.
	for _, change := range []bool{false, true} {
		if change {
			data[len(data)/2] ^= 1
		}

		if err := os.WriteFile(changed, data, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := verify(changed); (err != nil) != change {
			t.Errorf("changed %v: got %v", change, err)
		}
	}

	// Signing it again with the same name, as an attacker could, does not help.
	data[len(data)/2] ^= 1
	if err := os.WriteFile(changed, data, 0o600); err != nil {
		t.Fatal(err)
	}

	sign := exec.Command("codesign", "--force", "--sign", "-", "--identifier", "libop_sdk_ipc_client", changed)
	if out, err := sign.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if err := verify(changed); !errors.Is(err, ErrSignature) {
		t.Errorf("signed again: got %v", err)
	}
}
