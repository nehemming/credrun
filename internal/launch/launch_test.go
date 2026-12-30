//go:build unix

package launch_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/launch"
)

var errExec = errors.New("exec failed")

func TestReplace(t *testing.T) {
	t.Setenv("TOKEN", "old")
	t.Setenv("KEEP", "kept")

	dir := t.TempDir()
	program := launch.Program{
		Path: "/bin/x", Args: []string{"x", "a b"}, Env: map[string]string{"TOKEN": "hunter2"},
		Files: []launch.File{
			{Variable: "CONF", Name: "app.ini", Content: "pw=1"}, {Variable: "CONF2", Name: "app.ini", Content: "pw=2"},
		},
	}

	var env []string

	err := launch.Replace(program, dir, func(path string, args, e []string) error {
		if path != "/bin/x" || !slices.Equal(args, []string{"x", "a b"}) {
			t.Errorf("got %q %q", path, args)
		}

		env = e

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(env, "TOKEN=hunter2") || slices.Contains(env, "TOKEN=old") || !slices.Contains(env, "KEEP=kept") {
		t.Errorf("environment: %q", env)
	}

	for variable, want := range map[string]string{"CONF": "pw=1", "CONF2": "pw=2"} {
		path := filepath.Join(dir, variable, "app.ini")
		if !slices.Contains(env, variable+"="+path) {
			t.Errorf("%s is not set to %s", variable, path)
		}

		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: got %v, %v", path, info, err)
		}

		if data, _ := os.ReadFile(path); string(data) != want {
			t.Errorf("%s: got %q", path, data)
		}
	}
}

func TestReplaceErrors(t *testing.T) {
	fail := func(string, []string, []string) error { return errExec }

	if err := launch.Replace(launch.Program{Path: "x"}, "", fail); !errors.Is(err, errExec) {
		t.Errorf("exec: got %v", err)
	}

	err := launch.Replace(launch.Program{Env: map[string]string{"A": "hunter2\x00"}}, "", fail)
	if !errors.Is(err, launch.ErrVariable) || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("zero byte: got %v", err)
	}

	for name, file := range map[string]launch.File{
		"directory": {Variable: "a/b", Name: "f"},
		"file":      {Variable: "A", Name: "no/f"},
	} {
		if err := launch.Replace(launch.Program{Files: []launch.File{file}}, t.TempDir(), fail); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// shell returns a command that runs a script, with the private directory as $1.
func shell(script string) func(string) *exec.Cmd {
	return func(dir string) *exec.Cmd { return exec.Command("/bin/sh", "-c", script, "sh", dir) }
}

func wantEmpty(t *testing.T, dir string) {
	t.Helper()

	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("files are left: %v", left)
	}
}

func TestSupervise(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)

	var out strings.Builder

	code, err := launch.Supervise(func(dir string) *exec.Cmd {
		cmd := shell(`echo x > "$1/file"; ls -ld "$1" | cut -c1-10; exit 7`)(dir)
		cmd.Stdout = &out

		return cmd
	})
	if err != nil || code != 7 || out.String() != "drwx------\n" {
		t.Errorf("got %d, %v, %q", code, err, out.String())
	}

	wantEmpty(t, temp)
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errExec }

func TestSuperviseErrors(t *testing.T) {
	missing := func(string) *exec.Cmd { return exec.Command("/no/such/program") }
	if _, err := launch.Supervise(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing program: got %v", err)
	}

	_, err := launch.Supervise(func(dir string) *exec.Cmd {
		cmd := shell("echo x")(dir)
		cmd.Stdout = brokenWriter{}

		return cmd
	})
	if !errors.Is(err, errExec) {
		t.Errorf("output: got %v", err)
	}

	open := filepath.Join(t.TempDir(), "open")
	if err := errors.Join(os.Mkdir(open, 0o700), os.Chmod(open, 0o777)); err != nil {
		t.Fatal(err)
	}

	for dir, want := range map[string]string{".": "full path", open: "other users"} {
		t.Setenv("TMPDIR", dir)

		if _, err := launch.Supervise(missing); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("TMPDIR=%s: got %v", dir, err)
		}
	}

	t.Setenv("TMPDIR", "/no/such/directory")

	if _, err := launch.Supervise(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no temporary directory: got %v", err)
	}
}

// TestSignals sends signals to this process, as a shell or a terminal would.
func TestSignals(t *testing.T) {
	for name, test := range map[string]struct {
		signal syscall.Signal
		script string
		code   int
	}{
		"ends the program":   {syscall.SIGTERM, `touch "$READY"; sleep 10 & wait`, 128 + int(syscall.SIGTERM)},
		"abort":              {syscall.SIGABRT, `touch "$READY"; sleep 10 & wait`, 128 + int(syscall.SIGABRT)},
		"program handles it": {syscall.SIGHUP, `trap 'exit 3' HUP; touch "$READY"; sleep 10 & wait`, 3},
		"left to terminal":   {syscall.SIGINT, `trap 'exit 9' INT; touch "$READY"; sleep 1; exit 4`, 4},
	} {
		t.Run(name, func(t *testing.T) {
			temp, ready := t.TempDir(), filepath.Join(t.TempDir(), "ready")
			t.Setenv("TMPDIR", temp)
			t.Setenv("READY", ready)

			go func() {
				for range 500 {
					if _, err := os.Stat(ready); err == nil {
						_ = syscall.Kill(os.Getpid(), test.signal)

						return
					}

					time.Sleep(10 * time.Millisecond)
				}
			}()

			code, err := launch.Supervise(shell(test.script))
			if err != nil || code != test.code {
				t.Errorf("got %d, %v, want %d", code, err, test.code)
			}

			wantEmpty(t, temp)
		})
	}
}

func TestReportsFilesLeft(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Cleanup(func() {
		dirs, _ := filepath.Glob(filepath.Join(temp, "*", "sub"))
		for _, dir := range dirs {
			_ = os.Chmod(dir, 0o700)
		}
	})

	// The program makes a directory read-only, so the file in it cannot be removed.
	_, err := launch.Supervise(shell(`mkdir "$1/sub"; touch "$1/sub/f"; chmod 500 "$1/sub"`))
	if err == nil || !strings.Contains(err.Error(), "SECRETS LEFT ON DISK") || !strings.Contains(err.Error(), temp) {
		t.Errorf("got %v", err)
	}
}

// TestBecome covers only failure, because success replaces the test. TestProgram in
// cmd/credrun covers that.
func TestBecome(t *testing.T) {
	if err := launch.Become("/no/such/program", []string{"x"}, nil); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}
