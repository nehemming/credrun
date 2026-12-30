// Package settings finds the configuration that applies to a program: the user's own file,
// and the project file for the current directory.
package settings

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"syscall"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/paths"
	"github.com/nehemming/credrun/internal/trust"
)

var (
	// ErrNoProgram reports a program that no configuration file mentions.
	ErrNoProgram = errors.New("program is not configured")
	// ErrUntrusted reports a project file the user has not approved.
	ErrUntrusted = errors.New("project file is not trusted")
)

// PathVariable is the environment variable that names another configuration file.
const PathVariable = "CREDRUN_CONFIG"

// Path returns the path of the configuration file, if nothing on the command line names one.
func Path() (string, error) {
	if path := os.Getenv(PathVariable); path != "" {
		return path, nil
	}

	return wrap(paths.Config("config.yaml"))
}

// Load reads the user's configuration file.
func Load(path string) (*config.Config, error) {
	cfg, err := config.Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w (set up credrun with: credrun init)", err)
	}

	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}

	if err := drivers.Check(cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return cfg, nil
}

// Program returns the settings for a program. If useProject is set, those in the project
// file win, but only once the user has approved that file.
func Program(cfg *config.Config, name string, useProject bool) (config.Program, error) {
	var (
		project *config.Project
		trusted bool
		err     error
	)

	if useProject {
		if project, trusted, err = Project(); err != nil {
			return config.Program{}, err
		}
	}

	if project != nil {
		if program, found := project.Programs[name]; found {
			if !trusted {
				return config.Program{}, untrusted(project, name)
			}

			return program, nil
		}
	}

	program, found := cfg.Programs[name]
	if !found {
		return config.Program{}, fmt.Errorf("%w: %q (add it with: credrun add)", ErrNoProgram, name)
	}

	return program, nil
}

// Container is one that applies in the current directory.
type Container struct {
	config.Container
	// Untrusted is the reason that it cannot be used yet, or nil.
	Untrusted error
}

// Containers returns the containers that apply in the current directory, in the order of their
// names. Those in the project file win.
func Containers(cfg *config.Config) ([]Container, error) {
	project, trusted, err := Project()
	if err != nil {
		return nil, err
	}

	containers := map[string]Container{}
	for name, container := range cfg.Containers {
		containers[name] = Container{Container: container}
	}

	if project != nil {
		for name, container := range project.Containers {
			next := Container{Container: container}
			if !trusted {
				next.Untrusted = untrusted(project, name)
			}

			containers[name] = next
		}
	}

	return slices.SortedFunc(maps.Values(containers), func(a, b Container) int {
		return cmp.Compare(a.Name, b.Name)
	}), nil
}

func untrusted(project *config.Project, name string) error {
	return fmt.Errorf("%w: %s sets up %q (review and approve it with: credrun trust)", ErrUntrusted, project.Path, name)
}

// ProjectPath returns the path of the project file for the current directory, or "".
// Approval is recorded by path, so it has to be the same however the user got here.
// [os.Getwd] would keep symbolic links, and capital letters that differ from the disk's.
func ProjectPath() (path, dir string, err error) {
	if dir, err = syscall.Getwd(); err != nil {
		return "", "", fmt.Errorf("find current directory: %w", err)
	}

	if path, err = config.FindProject(dir); err != nil {
		return "", "", fmt.Errorf("find project: %w", err)
	}

	return path, dir, nil
}

// Project returns the project file for the current directory, or nil if there is
// none, and whether the user has approved it.
func Project() (project *config.Project, trusted bool, err error) {
	path, _, err := ProjectPath()
	if err != nil || path == "" {
		return nil, false, err
	}

	if project, err = config.LoadProject(path); err != nil {
		return nil, false, fmt.Errorf("load project: %w", err)
	}

	store, err := TrustStore()
	if err != nil {
		return nil, false, err
	}

	if trusted, err = store.Trusted(project.Path, project.Digest); err != nil {
		return nil, false, fmt.Errorf("check approval: %w", err)
	}

	return project, trusted, nil
}

func wrap(path string, err error) (string, error) {
	if err != nil {
		return "", fmt.Errorf("find credrun's files: %w", err)
	}

	return path, nil
}

// CheckRecord returns the path of the file that records which release of credrun was checked.
func CheckRecord() (string, error) {
	return wrap(paths.State("checked.json"))
}

// TrustStore returns the record of the project files that the user has approved.
func TrustStore() (*trust.Store, error) {
	path, err := wrap(paths.State("trusted.json"))
	if err != nil {
		return nil, err
	}

	return trust.NewStore(path), nil
}
