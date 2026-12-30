// Package credrun gives a program the secrets it needs, read from the user's password
// manager at that moment. It is what the credrun command is made of, for programs that
// want secrets without being started by that command, such as a service under development.
//
// The user's configuration file says where secrets are kept, and which of them each
// program gets. A program asks for its own entry by name, and reads it all at once, so that
// the user approves only once:
//
//	func main() {
//		credrun.Init()
//
//		client, err := credrun.Open(credrun.Options{})
//		...
//		secrets, err := client.Read(ctx, "myservice")
//		...
//		token, err := secrets.Get(ctx, "GITHUB_TOKEN")
//	}
//
// Building for macOS or Linux needs cgo to use 1Password, which credrun reaches through its app.
// A program built without it still compiles, and can use every other password manager.
//
// The credrun command ends as soon as it has handed secrets over. A program that uses this
// package holds them for as long as it runs, or until it drops them, and Go cannot wipe
// them from memory. It also has to protect itself from other code being loaded into it.
package credrun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/lookup"
	"github.com/nehemming/credrun/internal/provider/onepassword"
	"github.com/nehemming/credrun/internal/settings"
)

var (
	// ErrNotReady reports that the program did not call [Init] when it started.
	ErrNotReady = onepassword.ErrNotReady
	// ErrNoProgram reports a program that no configuration file mentions.
	ErrNoProgram = settings.ErrNoProgram
	// ErrUntrusted reports a project file the user has not approved.
	ErrUntrusted = settings.ErrUntrusted
	// ErrProvider reports a provider that cannot do what was asked.
	ErrProvider = drivers.ErrProvider
	// ErrNotFound reports a name that the program's configuration does not have.
	ErrNotFound = errors.New("secret not found")
)

// Init must be the first thing that main does, before the program reads its arguments or
// starts anything. A test binary that calls [Client.Read] needs it in TestMain.
//
// Some password managers approve a process, and let it read everything. So credrun asks from a
// second copy of the program, which ends once it has answered. In that copy Init does the work and never returns. In
// any other it returns at once.
func Init() {
	if code, helper := onepassword.NewApp().Start(context.Background(), os.Args[1:]); helper {
		os.Exit(code)
	}
}

// Options says which configuration to use. The zero value is the user's own.
type Options struct {
	// Config is the path of the configuration file. If it is empty, that is the one in the variable
	// CREDRUN_CONFIG, or else the usual one.
	Config string
	// Environment chooses where to read secrets that are kept in several environments.
	Environment string
	// Project also uses the project file for the current directory, which has to be
	// approved with "credrun trust". Its programs replace the user's own.
	Project bool
}

// Client reads the secrets that a configuration describes. Goroutines can share one.
type Client struct {
	options Options
	config  *config.Config
}

// Open reads the configuration. It does not contact a password manager. If there is no
// configuration file, the error matches [io/fs.ErrNotExist].
func Open(options Options) (*Client, error) {
	if options.Config == "" {
		path, err := settings.Path()
		if err != nil {
			return nil, fmt.Errorf("credrun: %w", err)
		}

		options.Config = path
	}

	cfg, err := settings.Load(options.Config)
	if err != nil {
		return nil, err
	}

	return &Client{options: options, config: cfg}, nil
}

// Program describes what a program is given.
type Program struct {
	// Name is its name in the configuration.
	Name string
	// Run is the program that the credrun command starts, and its first arguments. It is
	// empty if that is the name.
	Run []string
	// Variables are in the order of their names.
	Variables []Variable
}

// Variable is one value that a program is given.
type Variable struct {
	// Name is what [Secrets.Get] finds it by.
	Name string
	// File is the name of the file that the value is for, if it is made from a template.
	File string
}

// Program returns what the program with this name is given. It reads no secrets. It returns
// [ErrNoProgram] or [ErrUntrusted] if it cannot use the program's configuration.
func (c *Client) Program(name string) (Program, error) {
	found, err := c.find(name)
	if err != nil {
		return Program{}, err
	}

	program := Program{Name: found.Name, Run: found.Run}

	for _, variable := range found.Variables {
		described := Variable{Name: variable.Name}
		if variable.Kind == config.KindFile {
			described.File = variable.Template.FileName()
		}

		program.Variables = append(program.Variables, described)
	}

	return program, nil
}

// Read reads everything that the program with this name is given. It asks each password
// manager once, and the user has to approve, each time that Read is called. So call it once,
// when the program starts, and keep the result.
//
// It stops if ctx is canceled. It returns [ErrNotReady] if the program did not call [Init],
// and the errors of [Client.Program]. If any secret cannot be read, it returns no others.
func (c *Client) Read(ctx context.Context, name string) (*Secrets, error) {
	program, err := c.find(name)
	if err != nil {
		return nil, err
	}

	values, err := lookup.Secrets(ctx, c.config, program.Secrets(), c.options.Environment)
	if err != nil {
		return nil, fmt.Errorf("program %q: %w", program.Name, err)
	}

	secrets := &Secrets{values: map[string]Secret{}}

	for _, variable := range program.Variables {
		value := variable.Value

		switch variable.Kind {
		case config.KindSecret:
			value = values[variable.Secret]
		case config.KindFile:
			value, err = variable.Template.Render(func(secret string) string { return values[secret] })
			if err != nil {
				return nil, fmt.Errorf("file %s: %w", variable.Name, err)
			}
		case config.KindValue:
		}

		secrets.values[variable.Name] = Secret{value: &value}
	}

	return secrets, nil
}

// Status says whether one secret can be read.
type Status struct {
	// Secret is its name in the configuration.
	Secret string
	// Location is where it is kept, or empty if the configuration does not say.
	Location string
	// Err is the reason that it cannot be read, or nil.
	Err error
}

// Check finds out whether the secrets of these programs can be read, or those of every
// program if there are no names. It never returns their values. If [Options] has no
// environment, it checks them all. A secret that cannot be read is in the result, and not in
// the error, which is for problems that stop the whole check.
func (c *Client) Check(ctx context.Context, names ...string) ([]Status, error) {
	secrets, err := c.used(names)
	if err != nil {
		return nil, err
	}

	var failed []Status

	places := map[config.Place]string{}

	for _, secret := range secrets {
		for _, environment := range c.config.Secrets[secret].EnvironmentNames(c.options.Environment) {
			place, err := c.config.Locate(secret, environment)
			if err != nil {
				failed = append(failed, Status{Secret: secret, Err: err})

				continue
			}

			places[place] = cmp.Or(places[place], secret)
		}
	}

	checked := make([]Status, 0, len(places))

	for name, wanted := range lookup.ByProvider(maps.Keys(places)) {
		problems, err := c.problems(ctx, name, wanted)
		if ctx.Err() != nil {
			return nil, context.Cause(ctx) //nolint:wrapcheck // the caller sees its own cause
		}

		for i, place := range wanted {
			status := Status{Secret: places[place], Location: place.String(), Err: err}
			if err == nil {
				status.Err = problems[i]
			}

			checked = append(checked, status)
		}
	}

	return append(failed, checked...), nil
}

// problems asks one provider to check the secrets in these places.
func (c *Client) problems(ctx context.Context, name string, places []config.Place) ([]error, error) {
	source, err := drivers.Open(c.config, name)
	if err != nil {
		return nil, err
	}

	problems, err := source.Check(ctx, lookup.References(places))
	if err != nil {
		return nil, fmt.Errorf("provider %q: %w", name, err)
	}

	return problems, nil
}

func (c *Client) find(name string) (config.Program, error) {
	return settings.Program(c.config, name, c.options.Project)
}

// container returns the settings of a container, if there are any with this name.
func (c *Client) container(name string) (config.Container, bool, error) {
	if !c.options.Project {
		container, found := c.config.Containers[name]

		return container, found, nil
	}

	containers, err := settings.Containers(c.config)
	if err != nil {
		return config.Container{}, false, err
	}

	for _, container := range containers {
		if container.Name == name {
			return container.Container, true, container.Untrusted
		}
	}

	return config.Container{}, false, nil
}

// used returns the names of the secrets that the named programs and containers use, or all of
// them. It leaves out a project file the user has not approved, unless they name something in it.
func (c *Client) used(names []string) ([]string, error) {
	var secrets []string

	for _, name := range names {
		found, err := c.usedBy(name)
		if err != nil {
			return nil, err
		}

		secrets = append(secrets, found...)
	}

	if len(names) == 0 {
		secrets = secretsOf(c.config.Programs, c.config.Containers)

		if c.options.Project {
			project, trusted, err := settings.Project()
			if err != nil {
				return nil, err
			}

			if trusted {
				secrets = append(secrets, secretsOf(project.Programs, project.Containers)...)
			}
		}
	}

	slices.Sort(secrets)

	return slices.Compact(secrets), nil
}

func (c *Client) usedBy(name string) ([]string, error) {
	program, err := c.find(name)
	if !errors.Is(err, ErrNoProgram) {
		return program.Secrets(), err
	}

	container, found, failed := c.container(name)
	if failed != nil {
		return nil, failed
	}

	if !found {
		return nil, err
	}

	return container.SecretNames(), nil
}

func secretsOf(programs map[string]config.Program, containers map[string]config.Container) []string {
	var secrets []string
	for _, program := range programs {
		secrets = append(secrets, program.Secrets()...)
	}

	for _, container := range containers {
		secrets = append(secrets, container.SecretNames()...)
	}

	return secrets
}
