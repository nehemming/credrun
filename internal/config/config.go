// Package config reads credrun's configuration.
//
// There are two kinds of file. The user's own file says which password managers
// they use, where each secret is kept, and which secrets each program needs. A
// project file can only say which secrets a program needs, by name, so it cannot
// choose where secrets come from.
package config

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/nehemming/credrun/internal/privatefile"
)

// ProjectFile is the name of a project's own configuration file.
const ProjectFile = ".credrun.yaml"

var (
	// ErrInvalid reports a mistake in a configuration file.
	ErrInvalid = errors.New("invalid configuration")
	// ErrEnvironment reports a missing or unknown environment name.
	ErrEnvironment = errors.New("cannot choose an environment")
	// ErrUnknownSecret reports a secret name that the user's file does not define.
	ErrUnknownSecret = errors.New("unknown secret")
)

// Provider is an account with a password manager.
type Provider struct {
	// Type is the driver. A provider that does not say has the name of its driver.
	Type string
	// Disabled means that credrun must not use it. A provider is on unless the file says it is not.
	Disabled bool
	// Settings are the ones that this type of provider has. Only its driver knows them.
	Settings map[string]string
}

// UnmarshalYAML implements [yaml.Unmarshaler].
func (p *Provider) UnmarshalYAML(node *yaml.Node) error {
	file := struct {
		Type     string            `yaml:"type"`
		Enabled  bool              `yaml:"enabled"`
		Settings map[string]string `yaml:",inline"`
	}{Enabled: true}

	if err := node.Decode(&file); err != nil {
		return err //nolint:wrapcheck // decode adds the context
	}

	*p = Provider{Type: file.Type, Disabled: !file.Enabled, Settings: file.Settings}

	return nil
}

// Place is where a secret is kept.
type Place struct {
	Provider string `yaml:"provider"`
	// Ref is the provider's own address for the secret. Only the provider understands it.
	Ref string `yaml:"ref"`
}

// String returns the place in a form for messages.
func (p Place) String() string {
	return p.Provider + ": " + p.Ref
}

// Secret is one secret value, which can be kept in a different place for each environment.
type Secret struct {
	Place        `yaml:",inline"`
	Environments map[string]Place `yaml:"environments"`
}

// EnvironmentNames returns the environments to look at: the chosen one, or all of them. A
// secret without environments has one, named "".
func (s Secret) EnvironmentNames(chosen string) []string {
	switch {
	case len(s.Environments) == 0:
		return []string{""}
	case chosen != "":
		return []string{chosen}
	default:
		return slices.Sorted(maps.Keys(s.Environments))
	}
}

// Variable is an environment variable to set. One of Secret, Value and Template
// supplies its value, according to Kind.
type Variable struct {
	Name     string
	Kind     Kind
	Secret   string // the name of a secret
	Value    string
	Template Template
}

// Kind says where the value of a variable comes from.
type Kind int

const (
	// KindSecret is a secret value.
	KindSecret Kind = iota
	// KindValue is an ordinary value from the configuration file.
	KindValue
	// KindFile is the path of a temporary file made from a template.
	KindFile
)

// Program is what a program needs, with variables in name order.
type Program struct {
	Name    string
	Project bool
	// Run is the program to start, and its first arguments. It is empty if the name says it.
	Run       []string
	Variables []Variable
}

// Container is what a Docker container needs. It is for one image, or for the Compose file in
// one directory.
type Container struct {
	Name    string
	Project bool
	// Image is a name such as postgres, or postgres:17 for only that tag.
	Image string
	// Compose is the full path of a directory.
	Compose string
	// Secrets are the names of secrets, by the name of the file that each has in /run/secrets.
	Secrets map[string]string
	// Env has values that are not secret, for an image.
	Env map[string]string
}

// Config is the user's own configuration.
type Config struct {
	Path      string
	Providers map[string]Provider
	// DefaultProvider has the secrets that do not name a provider. It can be empty.
	DefaultProvider string
	Secrets         map[string]Secret
	Programs        map[string]Program
	Containers      map[string]Container
}

// Project is a project's configuration.
type Project struct {
	Path       string
	Programs   map[string]Program
	Containers map[string]Container
	// Digest identifies the content of the file and of its templates.
	Digest string
}

// needs is what a program or a shared block needs, as written in the file.
type needs struct {
	Include []string            `yaml:"include"`
	Secrets map[string]string   `yaml:"secrets"`
	Env     map[string]string   `yaml:"env"`
	Files   map[string]fileSpec `yaml:"files"`
}

// programSpec is a program, as written in the file.
type programSpec struct {
	Run   commandLine `yaml:"run"`
	needs `yaml:",inline"`
}

// commandLine is a program, or a list with a program and its first arguments.
type commandLine []string

// UnmarshalYAML implements [yaml.Unmarshaler].
func (c *commandLine) UnmarshalYAML(node *yaml.Node) error {
	var words []string

	if node.Kind == yaml.ScalarNode {
		if strings.ContainsAny(node.Value, " \t") {
			return fmt.Errorf("%w: write run as a list, such as [docker, compose]", ErrInvalid)
		}

		words = []string{node.Value}
	} else if err := node.Decode(&words); err != nil {
		return err //nolint:wrapcheck // decode adds the context
	}

	if len(words) == 0 || words[0] == "" || strings.HasPrefix(words[0], "-") {
		return fmt.Errorf("%w: run needs the name of a program", ErrInvalid)
	}

	*c = words

	return nil
}

// containerSpec is a container, as written in the file.
type containerSpec struct {
	Image   string            `yaml:"image"`
	Compose string            `yaml:"compose"`
	Secrets map[string]string `yaml:"secrets"`
	Env     map[string]string `yaml:"env"`
}

type fileSpec struct {
	Template string `yaml:"template"`
}

type projectFile struct {
	Shared     map[string]needs         `yaml:"shared"`
	Programs   map[string]programSpec   `yaml:"programs"`
	Containers map[string]containerSpec `yaml:"containers"`
}

type userFile struct {
	Providers       map[string]Provider `yaml:"providers"`
	DefaultProvider string              `yaml:"default_provider"`
	Secrets         map[string]Secret   `yaml:"secrets"`
	projectFile     `yaml:",inline"`
}

var (
	simpleName   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Load reads the user's configuration file.
func Load(path string) (*Config, error) {
	data, err := privatefile.Read(path)
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}

	return Parse(path, data)
}

// Parse reads the user's configuration from data. The path is used in messages and
// to find templates.
func Parse(path string, data []byte) (*Config, error) {
	var file userFile
	if err := decode(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	source := loader{dir: filepath.Dir(path)}

	programs, err := source.programs(file.projectFile)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	containers, err := source.containers(file.Containers)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	config := &Config{
		Path: path, Providers: file.Providers, DefaultProvider: file.DefaultProvider,
		Secrets: file.Secrets, Programs: programs, Containers: containers,
	}
	config.applyDefaults()

	if err := config.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return config, nil
}

// FindProject returns the path of the project file for dir: the nearest one in dir or
// a directory above it. It returns "" if there is none.
func FindProject(dir string) (string, error) {
	for {
		path := filepath.Join(dir, ProjectFile)

		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("find project file: %w", err)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}

		dir = parent
	}
}

// LoadProject reads a project file.
func LoadProject(path string) (*Project, error) {
	data, err := readInside(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("read project file: %w", err)
	}

	var file projectFile
	if err = decode(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	source := loader{dir: filepath.Dir(path), project: true, digest: sha256.New()}
	source.addToDigest(ProjectFile, data)

	programs, err := source.programs(file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	containers, err := source.containers(file.Containers)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return &Project{Path: path, Programs: programs, Containers: containers, Digest: hex.EncodeToString(source.digest.Sum(nil))}, nil
}

// Locate returns where a secret is kept in the given environment, which is "" if the user
// did not choose one.
func (c *Config) Locate(name, environment string) (Place, error) {
	secret, found := c.Secrets[name]
	if !found {
		return Place{}, fmt.Errorf("%w: %q is not in the secrets section of %s", ErrUnknownSecret, name, c.Path)
	}

	place := secret.Place

	if len(secret.Environments) > 0 {
		chosen, known := secret.Environments[environment]
		if !known {
			names := strings.Join(slices.Sorted(maps.Keys(secret.Environments)), ", ")
			if environment == "" {
				return Place{}, fmt.Errorf("%w: secret %q needs --env, one of: %s", ErrEnvironment, name, names)
			}

			return Place{}, fmt.Errorf("%w: secret %q has no %q, only: %s", ErrEnvironment, name, environment, names)
		}

		place.Ref = chosen.Ref
		if chosen.Provider != "" {
			place.Provider = chosen.Provider
		}
	}

	return place, nil
}

// applyDefaults gives a type to each provider, and a provider to each secret, that does not name one.
func (c *Config) applyDefaults() {
	for name, provider := range c.Providers {
		provider.Type = cmp.Or(provider.Type, name)
		c.Providers[name] = provider
	}

	for name, secret := range c.Secrets {
		if secret.Provider == "" {
			secret.Provider = c.DefaultProvider
			c.Secrets[name] = secret
		}
	}
}

func checkSecretName(name string) error {
	if !simpleName.MatchString(name) {
		return fmt.Errorf("%w: secret name %q can have only letters, digits, - and _", ErrInvalid, name)
	}

	return nil
}

func (c *Config) validate() error {
	for _, name := range slices.Sorted(maps.Keys(c.Providers)) {
		if !simpleName.MatchString(name) {
			return fmt.Errorf("%w: provider name %q can have only letters, digits, - and _", ErrInvalid, name)
		}
	}

	if _, found := c.Providers[c.DefaultProvider]; c.DefaultProvider != "" && !found {
		return fmt.Errorf("%w: default_provider is %q, which is not in the providers section", ErrInvalid, c.DefaultProvider)
	}

	for _, name := range slices.Sorted(maps.Keys(c.Secrets)) {
		if err := checkSecretName(name); err != nil {
			return err
		}

		if err := c.validateSecret(c.Secrets[name]); err != nil {
			return fmt.Errorf("secret %q: %w", name, err)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Programs)) {
		if err := c.validateUses(c.Programs[name].Secrets()); err != nil {
			return fmt.Errorf("program %q: %w", name, err)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Containers)) {
		if err := c.validateUses(c.Containers[name].SecretNames()); err != nil {
			return fmt.Errorf("container %q: %w", name, err)
		}
	}

	return nil
}

func (c *Config) validateUses(secrets []string) error {
	for _, secret := range secrets {
		if _, found := c.Secrets[secret]; !found {
			return fmt.Errorf("%w: secret %q is not in the secrets section", ErrInvalid, secret)
		}
	}

	return nil
}

func (c *Config) validateSecret(secret Secret) error {
	if len(secret.Environments) == 0 {
		return c.validatePlace(secret.Place)
	}

	if secret.Ref != "" {
		return fmt.Errorf("%w: use ref or environments, not both", ErrInvalid)
	}

	for _, name := range slices.Sorted(maps.Keys(secret.Environments)) {
		if !simpleName.MatchString(name) {
			return fmt.Errorf("%w: environment name %q can have only letters, digits, - and _", ErrInvalid, name)
		}

		place := secret.Environments[name]
		if place.Provider == "" {
			place.Provider = secret.Provider
		}

		if err := c.validatePlace(place); err != nil {
			return fmt.Errorf("environment %q: %w", name, err)
		}
	}

	return nil
}

func (c *Config) validatePlace(place Place) error {
	if place.Provider == "" {
		return fmt.Errorf("%w: needs a provider, because there is no default_provider", ErrInvalid)
	}

	if _, found := c.Providers[place.Provider]; !found {
		return fmt.Errorf("%w: provider %q is not in the providers section", ErrInvalid, place.Provider)
	}

	if place.Ref == "" || strings.ContainsFunc(place.Ref, notPrintable) {
		return fmt.Errorf("%w: needs a ref, the provider's address for the secret", ErrInvalid)
	}

	return nil
}

// Secrets returns the names of the secrets the variable uses.
func (v Variable) Secrets() []string {
	switch v.Kind {
	case KindSecret:
		return []string{v.Secret}
	case KindFile:
		return v.Template.Secrets
	case KindValue:
	}

	return nil
}

// Secrets returns the names of the secrets the program uses, in order and without
// duplicates.
func (p Program) Secrets() []string {
	var names []string
	for _, variable := range p.Variables {
		names = append(names, variable.Secrets()...)
	}

	slices.Sort(names)

	return slices.Compact(names)
}

// SecretNames returns the names of the secrets the container uses, in order and without
// duplicates.
func (c Container) SecretNames() []string {
	return slices.Compact(slices.Sorted(maps.Values(c.Secrets)))
}

// decode reads one YAML document and rejects settings that do not exist, so that a
// misspelled name is reported.
func decode(data []byte, into any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	if err := decoder.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: the file must hold one YAML document", ErrInvalid)
	}

	return nil
}

// CheckVariableName reports a name that an environment variable cannot have.
func CheckVariableName(name string) error {
	if !variableName.MatchString(name) {
		return fmt.Errorf("%w: variable name %q can have only letters, digits and _", ErrInvalid, name)
	}

	return nil
}

func validProgramName(name string) bool {
	const longest = 100 // so that a name cannot push the rest of a table out of view

	return name != "" && len(name) <= longest && !strings.HasPrefix(name, "-") && !strings.Contains(name, " ") &&
		!strings.ContainsFunc(name, notPrintable)
}

// notPrintable finds characters that could change how a terminal shows a name.
func notPrintable(r rune) bool {
	return !unicode.IsPrint(r)
}
