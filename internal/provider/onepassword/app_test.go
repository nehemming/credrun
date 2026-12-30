package onepassword

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	sdk "github.com/1password/onepassword-sdk-go"
)

// TestConnectChecksFirst makes sure that nothing is loaded until the library is checked.
func TestConnectChecksFirst(t *testing.T) {
	step := ""
	app := App{
		FindLibrary: func() (string, error) { return "lib", failAt(step, "find") },
		Verify: func(path string) error {
			if path != "lib" {
				t.Errorf("checked %q", path)
			}

			return failAt(step, "verify")
		},
		NewClient: func(context.Context, string) (*sdk.Client, error) {
			if step != "open" {
				t.Errorf("opened after a failure to %s", step)
			}

			return nil, errFake
		},
	}

	for _, step = range []string{"find", "verify", "open"} {
		if _, err := app.connect(t.Context(), "Mine"); !errors.Is(err, errFake) {
			t.Errorf("%s: got %v", step, err)
		}
	}
}

var errFake = errors.New("fake")

func failAt(step, name string) error {
	if step == name {
		return errFake
	}

	return nil
}

func TestFindLibrary(t *testing.T) {
	first, second := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")

	if _, err := findLibrary([]string{first, second}); !errors.Is(err, errNotInstalled) {
		t.Errorf("got %v", err)
	}

	for _, want := range []string{second, first} {
		if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		if got, err := findLibrary([]string{first, second}); err != nil || got != want {
			t.Errorf("got %q, %v", got, err)
		}
	}
}

func TestHelperEnvironment(t *testing.T) {
	got := helperEnvironment([]string{"A=1", "DYLD_LIBRARY_PATH=/evil", "DYLD_INSERT_LIBRARIES=/evil/x", "LD_PRELOAD=/evil/x", "B=DYLD_"})
	if !slices.Equal(got, []string{"A=1", "B=DYLD_"}) {
		t.Errorf("got %q", got)
	}
}
