// Package launch starts a program with extra environment variables and files.
package launch

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/privatefile"
)

// ErrVariable reports a value that an environment variable cannot hold.
var ErrVariable = errors.New("cannot set variable")

var errDirectory = errors.New("cannot use the temporary directory")

// signalExit is what shells add to a signal number to make an exit code.
const signalExit = 128

// File is a private file that exists while the program runs. The variable holds its path.
type File struct {
	Variable string
	Name     string
	Content  string
}

// Program is what to start.
type Program struct {
	Path string
	// Args holds the program's name as it was typed, then its arguments.
	Args []string
	// Env is added to the environment that credrun was started with.
	Env   map[string]string
	Files []File
}

// Exec replaces this process with another. It returns only if that fails.
type Exec func(path string, args, env []string) error

// Replace writes the program's files in dir, and then turns this process into the
// program, so that no credrun process is left holding its secrets. It returns only if
// that fails.
func Replace(program Program, dir string, replace Exec) error {
	env := maps.Clone(program.Env)
	if env == nil {
		env = map[string]string{}
	}

	for _, file := range program.Files {
		// Two templates can have the same file name, so each file has its own directory.
		path := filepath.Join(dir, file.Variable, file.Name)
		if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("create directory for files: %w", err)
		}

		if err := os.WriteFile(path, []byte(file.Content), 0o600); err != nil {
			return fmt.Errorf("write file for %s: %w", file.Variable, err)
		}

		env[file.Variable] = path
	}

	for _, name := range slices.Sorted(maps.Keys(env)) {
		if strings.ContainsRune(env[name], 0) {
			return fmt.Errorf("%w: the value of %s contains a zero byte", ErrVariable, name)
		}
	}

	if err := replace(program.Path, program.Args, environment(os.Environ(), env)); err != nil {
		return fmt.Errorf("start %s: %w", program.Path, err)
	}

	return nil
}

// Supervise makes a private directory for a program's files, runs a command that uses it,
// and deletes it when the command ends. It returns the command's exit code. The process
// that calls this never sees the secrets.
func Supervise(command func(dir string) *exec.Cmd) (code int, err error) {
	// Catch signals before making anything, so that none can end credrun while the files
	// exist.
	signals := make(chan os.Signal, 8)

	caught := interrupt.Signals(
		syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGABRT, syscall.SIGTRAP)
	if len(caught) > 0 {
		signal.Notify(signals, caught...)
	}

	defer signal.Stop(signals)

	parent := os.TempDir()
	if !filepath.IsAbs(parent) {
		return 0, fmt.Errorf("%w: TMPDIR must be a full path", errDirectory)
	}

	if err = privatefile.CheckDirectory(parent); err != nil {
		return 0, fmt.Errorf("%w: %w", errDirectory, err)
	}

	dir, err := os.MkdirTemp(parent, "credrun-") // only its owner can open it
	if err != nil {
		return 0, fmt.Errorf("create directory for files: %w", err)
	}

	defer func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("SECRETS LEFT ON DISK, delete %s: %w", dir, removeErr))
		}
	}()

	return wait(command(dir), signals)
}

// wait runs cmd until it ends and passes signals on to it.
func wait(cmd *exec.Cmd, signals <-chan os.Signal) (int, error) {
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start %s: %w", cmd.Path, err)
	}

	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	for {
		select {
		case received := <-signals:
			// The terminal sends Ctrl-C and Ctrl-\ to the program as well.
			if received != syscall.SIGINT && received != syscall.SIGQUIT {
				_ = cmd.Process.Signal(received) // fails only if the program has just ended
			}
		case err := <-done:
			return exitCode(cmd, err)
		}
	}
}

func exitCode(cmd *exec.Cmd, err error) (int, error) {
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, fmt.Errorf("run %s: %w", cmd.Path, err)
	}

	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return signalExit + int(status.Signal()), nil
	}

	return cmd.ProcessState.ExitCode(), nil
}

// environment returns base with the variables in set added or replaced.
func environment(base []string, set map[string]string) []string {
	result := slices.DeleteFunc(slices.Clone(base), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		_, replaced := set[name]

		return replaced
	})

	for _, name := range slices.Sorted(maps.Keys(set)) {
		result = append(result, name+"="+set[name])
	}

	return result
}
