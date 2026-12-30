package config

import (
	"fmt"
	"hash"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/nehemming/credrun/internal/privatefile"
)

// loader turns the needs written in one file into programs.
type loader struct {
	dir     string
	project bool
	digest  hash.Hash // nil for the user's own file
}

func (l *loader) programs(file projectFile) (map[string]Program, error) {
	shared := map[string]map[string]Variable{}

	for _, name := range slices.Sorted(maps.Keys(file.Shared)) {
		block := file.Shared[name]
		if len(block.Include) > 0 {
			return nil, fmt.Errorf("%w: shared block %q cannot include other blocks", ErrInvalid, name)
		}

		variables, err := l.variables(block)
		if err != nil {
			return nil, fmt.Errorf("shared block %q: %w", name, err)
		}

		shared[name] = variables
	}

	programs := map[string]Program{}

	for _, name := range slices.Sorted(maps.Keys(file.Programs)) {
		if !validProgramName(name) {
			return nil, fmt.Errorf("%w: program name %q", ErrInvalid, name)
		}

		own, err := l.variables(file.Programs[name].needs)
		if err != nil {
			return nil, fmt.Errorf("program %q: %w", name, err)
		}

		// Later blocks replace earlier ones, and the program's own settings come last.
		merged := map[string]Variable{}

		for _, include := range file.Programs[name].Include {
			block, found := shared[include]
			if !found {
				return nil, fmt.Errorf("%w: program %q includes %q, which is not in the shared section",
					ErrInvalid, name, include)
			}

			maps.Copy(merged, block)
		}

		maps.Copy(merged, own)

		program := Program{Name: name, Project: l.project, Run: file.Programs[name].Run}
		for _, variable := range slices.Sorted(maps.Keys(merged)) {
			program.Variables = append(program.Variables, merged[variable])
		}

		programs[name] = program
	}

	return programs, nil
}

// imageName matches the name of an image, with a tag or digest or without.
var imageName = regexp.MustCompile(`^[a-z0-9][A-Za-z0-9._:/@-]*$`)

func (l *loader) containers(specs map[string]containerSpec) (map[string]Container, error) {
	containers := map[string]Container{}

	for _, name := range slices.Sorted(maps.Keys(specs)) {
		container, err := l.container(specs[name])
		if err != nil {
			return nil, fmt.Errorf("container %q: %w", name, err)
		}

		if !simpleName.MatchString(name) {
			return nil, fmt.Errorf("%w: container name %q can have only letters, digits, - and _", ErrInvalid, name)
		}

		container.Name, container.Project = name, l.project
		containers[name] = container
	}

	return containers, nil
}

func (l *loader) container(spec containerSpec) (Container, error) {
	container := Container{Image: spec.Image, Secrets: spec.Secrets, Env: spec.Env}

	switch {
	case (spec.Image == "") == (spec.Compose == ""):
		return Container{}, fmt.Errorf("%w: needs either image or compose", ErrInvalid)
	case spec.Image != "" && !imageName.MatchString(spec.Image):
		return Container{}, fmt.Errorf("%w: image %q is not a valid name", ErrInvalid, spec.Image)
	case spec.Compose != "" && len(spec.Env) > 0:
		return Container{}, fmt.Errorf("%w: put env in the Compose file instead", ErrInvalid)
	}

	if spec.Compose != "" {
		dir, err := l.directory(spec.Compose)
		if err != nil {
			return Container{}, err
		}

		container.Compose = dir
	}

	for _, file := range slices.Sorted(maps.Keys(spec.Secrets)) {
		if !secretFile.MatchString(file) {
			return Container{}, fmt.Errorf("%w: %q is not a valid file name", ErrInvalid, file)
		}

		if err := checkSecretName(spec.Secrets[file]); err != nil {
			return Container{}, err
		}
	}

	for _, name := range slices.Sorted(maps.Keys(spec.Env)) {
		if err := CheckVariableName(name); err != nil {
			return Container{}, err
		}
	}

	return container, nil
}

// secretFile matches the name of a file in /run/secrets.
var secretFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// directory returns the full path of a directory. In a project file it has to be inside the
// project, so that a project cannot speak for another one.
func (l *loader) directory(name string) (string, error) {
	if l.project && !filepath.IsLocal(name) {
		return "", fmt.Errorf("%w: write %q as a path inside the project", ErrInvalid, name)
	}

	if rest, found := strings.CutPrefix(name, "~/"); found {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}

		name = filepath.Join(home, rest)
	}

	if !filepath.IsAbs(name) {
		name = filepath.Join(l.dir, name)
	}

	return filepath.Clean(name), nil
}

func (l *loader) variables(from needs) (map[string]Variable, error) {
	variables := map[string]Variable{}

	add := func(variable Variable) error {
		if !variableName.MatchString(variable.Name) {
			return fmt.Errorf("%w: %q is not a valid environment variable name", ErrInvalid, variable.Name)
		}

		if _, found := variables[variable.Name]; found {
			return fmt.Errorf("%w: %s is set more than once", ErrInvalid, variable.Name)
		}

		variables[variable.Name] = variable

		return nil
	}

	for _, name := range slices.Sorted(maps.Keys(from.Secrets)) {
		secret := from.Secrets[name]
		if err := checkSecretName(secret); err != nil {
			return nil, err
		}

		if err := add(Variable{Name: name, Kind: KindSecret, Secret: secret}); err != nil {
			return nil, err
		}
	}

	for _, name := range slices.Sorted(maps.Keys(from.Env)) {
		if err := add(Variable{Name: name, Kind: KindValue, Value: from.Env[name]}); err != nil {
			return nil, err
		}
	}

	for _, name := range slices.Sorted(maps.Keys(from.Files)) {
		template, err := l.template(from.Files[name].Template)
		if err != nil {
			return nil, fmt.Errorf("file %s: %w", name, err)
		}

		if err := add(Variable{Name: name, Kind: KindFile, Template: template}); err != nil {
			return nil, err
		}
	}

	return variables, nil
}

// template reads a template now, not when it is used, so that the text credrun uses is
// the text the user approved.
func (l *loader) template(name string) (Template, error) {
	if name == "" {
		return Template{}, fmt.Errorf("%w: needs a template", ErrInvalid)
	}

	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.dir, path)
	}

	var (
		data []byte
		err  error
	)

	if l.project {
		// With a name such as link/../file, the path that the user sees could be a different
		// file from the one that is used.
		if plain := filepath.FromSlash(name); !filepath.IsLocal(plain) || filepath.Clean(plain) != plain {
			return Template{}, fmt.Errorf("%w: write template %q as a plain path inside the project", ErrInvalid, name)
		}

		data, err = readInside(l.dir, name)
	} else {
		data, err = privatefile.Read(path)
	}

	if err != nil {
		return Template{}, fmt.Errorf("read template: %w", err)
	}

	l.addToDigest(name, data)

	return newTemplate(path, string(data))
}

// addToDigest includes the lengths, so that text cannot move between a name and its
// data without changing the digest.
func (l *loader) addToDigest(name string, data []byte) {
	if l.digest != nil {
		_, _ = fmt.Fprintf(l.digest, "%d:%s%d:", len(name), name, len(data))
		l.digest.Write(data)
	}
}

// maxProjectFile limits the files that credrun reads before the user approves a project.
const maxProjectFile = 1 << 20

// readInside reads a file in dir. It fails if the name, or a symbolic link, leads
// outside dir.
func readInside(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open directory: %w", err)
	}

	defer func() { _ = root.Close() }()

	// Without NONBLOCK, opening a named pipe would wait for ever.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("read a file inside %s: %w", dir, err)
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("read a file inside %s: %w", dir, err)
	}

	if !info.Mode().IsRegular() || info.Size() > maxProjectFile {
		return nil, fmt.Errorf("%w: %q must be an ordinary file, of at most 1 MiB", ErrInvalid, name)
	}

	data, err := io.ReadAll(io.LimitReader(file, maxProjectFile))
	if err != nil {
		return nil, fmt.Errorf("read a file inside %s: %w", dir, err)
	}

	return data, nil
}
