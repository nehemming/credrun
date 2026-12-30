package trust_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nehemming/credrun/internal/trust"
)

func trusted(t *testing.T, store *trust.Store, project, digest string) bool {
	t.Helper()

	ok, err := store.Trusted(project, digest)
	if err != nil {
		t.Fatal(err)
	}

	return ok
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "trusted.json")
	store := trust.NewStore(path)

	if trusted(t, store, "/a", "1") || trusted(t, store, "/a", "") {
		t.Error("nothing is approved yet")
	}

	if err := store.Add("/a", "1"); err != nil {
		t.Fatal(err)
	}

	store = trust.NewStore(path)
	if !trusted(t, store, "/a", "1") {
		t.Error("approval was not kept")
	}

	if trusted(t, store, "/a", "2") || trusted(t, store, "/b", "1") {
		t.Error("approval must cover only that file and content")
	}

	if err := store.Remove("/a"); err != nil {
		t.Fatal(err)
	}

	if trusted(t, store, "/a", "1") {
		t.Error("approval was not withdrawn")
	}

	if err := store.Remove("/a"); !errors.Is(err, trust.ErrNotApproved) {
		t.Errorf("got %v", err)
	}
}

func TestStoreNull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trusted.json")
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := trust.NewStore(path).Add("/a", "1"); err != nil {
		t.Error(err)
	}
}

func TestStoreErrors(t *testing.T) {
	dir := t.TempDir()

	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, path := range map[string]string{"broken": broken, "directory": dir} {
		t.Run(name, func(t *testing.T) {
			store := trust.NewStore(path)

			if ok, err := store.Trusted("/a", "1"); err == nil || ok {
				t.Error("Trusted gave no error")
			}

			if store.Add("/a", "1") == nil {
				t.Error("Add gave no error")
			}

			if store.Remove("/a") == nil {
				t.Error("Remove gave no error")
			}
		})
	}

	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}

	// Windows has access lists instead of modes.
	if trust.NewStore(filepath.Join(locked, "f")).Add("/a", "1") == nil && runtime.GOOS != "windows" {
		t.Error("Add to a locked directory gave no error")
	}
}
