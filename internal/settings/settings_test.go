//go:build unix

package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/settings"
)

func TestPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CREDRUN_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "relative") // the rules for this variable say to ignore it
	t.Setenv("XDG_STATE_HOME", "/state")

	if got, err := settings.Path(); err != nil || got != filepath.Join(home, ".config/credrun/config.yaml") {
		t.Errorf("got %q, %v", got, err)
	}

	if got, err := settings.CheckRecord(); err != nil || got != "/state/credrun/checked.json" {
		t.Errorf("got %q, %v", got, err)
	}
}

// TestProjectPath makes sure that a project has one path, however the user got there.
func TestProjectPath(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err = os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	want := filepath.Join(real, config.ProjectFile)
	if err = os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(link)

	if got, dir, err := settings.ProjectPath(); err != nil || got != want || dir != real {
		t.Errorf("got %q in %q, %v", got, dir, err)
	}
}
