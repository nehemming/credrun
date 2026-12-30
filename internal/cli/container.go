package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/coredump"
	"github.com/nehemming/credrun/internal/docker"
	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/launch"
	"github.com/nehemming/credrun/internal/lookup"
	"github.com/nehemming/credrun/internal/settings"
)

// dockerProgram is the program whose containers can have secrets of their own.
const dockerProgram = "docker"

// errContainer reports that credrun cannot tell which container settings to use.
var errContainer = errors.New("cannot choose container settings")

func (a *App) addContainer(_ context.Context, opts options, args []string) (int, error) {
	const synopsis = "container add NAME (--image IMAGE | --compose DIRECTORY) --secret FILE=SECRET... [--var VARIABLE=VALUE]..."

	var (
		image, compose  string
		plain           bool
		secrets, values settingList
	)

	flags := newFlags("container add")
	flags.StringVar(&image, "image", "", "the `image` that docker run uses, with a tag or for all of them")
	flags.StringVar(&compose, "compose", "", "the `directory` of a Compose file")
	secrets.option(flags, "secret", "put a secret in the file /run/secrets/FILE: `FILE=SECRET`")
	values.option(flags, "var", "with --image, set a variable that is not secret: `VARIABLE=VALUE`")
	flags.BoolVar(&plain, "plain", false, "allow --var for a variable with a name like a secret")

	name, err := a.parseNamed(flags, args, synopsis)
	if err != nil {
		return 0, err
	}

	if len(secrets) == 0 {
		return 0, fmt.Errorf("%w: credrun %s", ErrUsage, synopsis)
	}

	if image != "" && compose != "" {
		return 0, fmt.Errorf("%w: use either --image or --compose", ErrUsage)
	}

	target := "image: " + config.Quote(image)
	if compose != "" {
		target = "compose: " + config.Quote(compose)
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		body, err := containerBody(cfg, secrets, values, plain)
		if err != nil {
			return nil, err
		}

		if data, err = config.Insert(data, "containers", name, append([]string{target}, body...)); err != nil {
			return nil, fmt.Errorf("add container: %w", err)
		}

		return data, nil
	})
}

// containerBody returns the lines for what a container is given.
func containerBody(cfg *config.Config, secrets, values settingList, plain bool) ([]string, error) {
	body := []string{"secrets:"}

	for _, next := range secrets {
		file, secret, err := knownSecret(cfg, next)
		if err != nil {
			return nil, err
		}

		body = append(body, "  "+config.Quote(file)+": "+config.Quote(secret))
	}

	if len(values) > 0 {
		body = append(body, "env:")
	}

	for _, next := range values {
		variable, value, err := plainValue(next, plain)
		if err != nil {
			return nil, err
		}

		body = append(body, "  "+config.Quote(variable)+": "+config.Quote(value))
	}

	return body, nil
}

// launchDocker runs docker. The containers that it makes get the secrets that are configured
// for them. Docker itself, and every other docker command, get none.
func (a *App) launchDocker(ctx context.Context, cfg *config.Config, opts options, args []string) (int, error) {
	path, err := exec.LookPath(args[0])
	if err != nil {
		return 0, fmt.Errorf("find program: %w", err)
	}

	command, err := docker.Parse(args[1:])
	if err != nil {
		return 0, err
	}

	chosen, found, err := a.chooseContainer(cfg, opts.profile, command)
	if err != nil {
		return 0, err
	}

	start := launch.Program{Path: path, Args: args}

	if !found {
		return 0, a.become(start)
	}

	allowCoreDump := coredump.Forbid()

	if err := a.prepareContainer(ctx, cfg, opts, chosen, command, &start); err != nil {
		return 0, err
	}

	allowCoreDump()

	return 0, a.become(start)
}

func (a *App) become(start launch.Program) error {
	if err := launch.Replace(start, "", a.Exec); err != nil {
		return fmt.Errorf("launch: %w", err)
	}

	return nil
}

// prepareContainer reads a container's secrets. For docker run it also makes the container and
// puts them in it, so that only starting it is left.
func (a *App) prepareContainer(
	ctx context.Context, cfg *config.Config, opts options, chosen config.Container, command docker.Command, start *launch.Program,
) error {
	ctx, stop := interrupt.Context(ctx)
	defer stop()

	client := docker.Client{Path: start.Path, Stderr: a.Stderr}

	if command.Kind == docker.Compose {
		variables, err := client.Variables(ctx, command)
		if err != nil {
			return err
		}

		limited, stop := opts.limit(ctx)
		defer stop()

		start.Env, err = composeEnvironment(limited, cfg, opts.env, chosen, variables)

		return canceled(limited, err)
	}

	// Docker can take minutes to fetch an image, so read the secrets after that.
	id, err := client.Create(ctx, command, chosen.Env)
	if err != nil {
		return canceled(ctx, err)
	}

	limited, stopLimit := opts.limit(ctx)
	defer stopLimit()

	secrets, err := lookup.Secrets(limited, cfg, chosen.SecretNames(), opts.env)
	err = canceled(limited, err)

	if err == nil {
		files := map[string]string{}
		for file, name := range chosen.Secrets {
			files[file] = secrets[name]
		}

		err = client.Copy(ctx, command, id, files)
	}

	if err != nil {
		const limit = 10 * time.Second

		// Delete it even if the user has pressed Ctrl-C.
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
		defer cancel()

		return errors.Join(canceled(ctx, fmt.Errorf("container %q: %w", chosen.Name, err)), client.Remove(clean, command, id))
	}

	start.Args = append([]string{start.Args[0]}, command.StartArgs(id)...)

	return nil
}

// canceled returns the cause if the user has stopped the work, and err if not.
func canceled(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx) //nolint:wrapcheck // Run looks for this cause
	}

	return err
}

// composeEnvironment returns the variables that the Compose file takes its secrets from.
func composeEnvironment(
	ctx context.Context, cfg *config.Config, environment string, chosen config.Container, variables map[string]string,
) (map[string]string, error) {
	for file := range chosen.Secrets {
		if variables[file] == "" {
			return nil, fmt.Errorf("%w: container %q has a secret %q, but the Compose file has no secret of that name "+
				"with an environment setting", errContainer, chosen.Name, file)
		}
	}

	secrets, err := lookup.Secrets(ctx, cfg, chosen.SecretNames(), environment)
	if err != nil {
		return nil, fmt.Errorf("container %q: %w", chosen.Name, err)
	}

	env := map[string]string{}
	for file, name := range chosen.Secrets {
		env[variables[file]] = secrets[name]
	}

	return env, nil
}

// chooseContainer finds the settings for the container that a command makes. If there are none,
// it says so, because the user may expect some.
func (a *App) chooseContainer(cfg *config.Config, name string, command docker.Command) (chosen config.Container, found bool, err error) {
	if command.Kind == docker.Other {
		return config.Container{}, false, nil
	}

	all, err := settings.Containers(cfg)
	if err != nil {
		return config.Container{}, false, err
	}

	what, dir := "image "+command.Image, ""
	if command.Kind == docker.Compose {
		if dir, err = command.ComposeDirectory(); err != nil {
			return config.Container{}, false, err
		}

		what = "the Compose file in " + cmp.Or(dir, "this directory")
	}

	var names []string

	matching := slices.DeleteFunc(all, func(c settings.Container) bool {
		return (name != "" && c.Name != name) || !isFor(c.Container, command, dir)
	})

	for _, container := range matching {
		names = append(names, container.Name)
	}

	switch {
	case len(matching) == 0 && name != "":
		return config.Container{}, false, fmt.Errorf("%w: there are none called %q for %s", errContainer, name, what)
	case len(matching) == 0:
		a.warn("credrun: there are no container settings for " + what + ", so it gets no secrets")

		return config.Container{}, false, nil
	case len(matching) > 1:
		return config.Container{}, false, fmt.Errorf("%w: several are for %s, so choose one with --profile: %s",
			errContainer, what, strings.Join(names, ", "))
	}

	return matching[0].Container, true, matching[0].Untrusted
}

func isFor(container config.Container, command docker.Command, dir string) bool {
	if command.Kind == docker.Compose {
		return container.Compose != "" && docker.RealPath(container.Compose) == dir
	}

	return container.Image != "" && docker.Matches(container.Image, command.Image)
}
