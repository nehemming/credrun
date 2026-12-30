package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/settings"
)

// configured is a program or a container, with where it is configured.
type configured struct {
	name, source string
	// target is what it is for: a program, an image or the directory of a Compose file.
	target  string
	given   []string
	secrets []string

	isContainer bool
}

// notTrusted is the source of an entry in a project file that the user has not approved.
const notTrusted = "project (not trusted)"

// all returns the programs, and then the containers, that apply in the current directory. Those
// that come from a project file the user has not approved are included, and marked.
func all(cfg *config.Config) ([]configured, error) {
	project, trusted, err := settings.Project()
	if err != nil {
		return nil, err
	}

	programs := maps.Clone(cfg.Programs)
	if project != nil {
		maps.Copy(programs, project.Programs)
	}

	source := func(isProject bool) string {
		switch {
		case !isProject:
			return "yours"
		case trusted:
			return "project"
		default:
			return notTrusted
		}
	}

	var found []configured

	for _, name := range slices.Sorted(maps.Keys(programs)) {
		program := programs[name]

		next := configured{
			name: name, source: source(program.Project), secrets: program.Secrets(),
			target: cmp.Or(strings.Join(program.Run, " "), name),
		}
		for _, variable := range program.Variables {
			next.given = append(next.given, variable.Name)
		}

		found = append(found, next)
	}

	containers, err := settings.Containers(cfg)
	if err != nil {
		return nil, err
	}

	for _, container := range containers {
		found = append(found, configured{
			name: container.Name, source: source(container.Project), secrets: container.SecretNames(),
			target: containerTarget(container.Container), isContainer: true,
			given: slices.Concat(slices.Sorted(maps.Keys(container.Env)), secretFiles(container.Container)),
		})
	}

	return found, nil
}

func containerTarget(container config.Container) string {
	if container.Compose != "" {
		return "compose " + container.Compose
	}

	return "image " + container.Image
}

func secretFiles(container config.Container) []string {
	files := slices.Sorted(maps.Keys(container.Secrets))
	for i, file := range files {
		files[i] = "/run/secrets/" + file
	}

	return files
}

func (a *App) list(_ context.Context, opts options, args []string) (int, error) {
	if _, err := a.parse(newFlags("ls"), args, "ls", 0, 0); err != nil {
		return 0, err
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	found, err := all(cfg)
	if err != nil {
		return 0, err
	}

	rows := [][]string{{"NAME", "FOR", "FROM", "GETS", "SECRETS"}}
	for _, next := range found {
		rows = append(rows, []string{
			next.name, next.target, next.source, strings.Join(next.given, ", "), strings.Join(next.secrets, ", "),
		})
	}

	a.table(rows)

	return 0, nil
}

func (a *App) show(_ context.Context, opts options, args []string) (int, error) {
	flags := newFlags("show")
	envFlag(flags, &opts)

	args, err := a.parse(flags, args, "show [--env NAME] NAME", 1, 1)
	if err != nil {
		return 0, err
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	variables, err := variablesOf(cfg, args[0])
	if err != nil {
		return 0, err
	}

	rows := [][]string{{"NAME", "KIND", "VALUE", "KEPT IN"}}

	for _, variable := range variables {
		row := describeVariable(variable)
		if variable.Kind == config.KindSecret {
			place, err := cfg.Locate(variable.Secret, opts.env)
			if err != nil {
				return 0, fmt.Errorf("%q: %w", args[0], err)
			}

			row = append(row, place.String())
		}

		rows = append(rows, row)
	}

	a.table(rows)

	return 0, nil
}

// variablesOf returns what a program or a container is given. The files of a container are
// described as if they were variables.
func variablesOf(cfg *config.Config, name string) ([]config.Variable, error) {
	program, err := settings.Program(cfg, name, true)
	if !errors.Is(err, settings.ErrNoProgram) {
		return program.Variables, err
	}

	containers, failed := settings.Containers(cfg)
	if failed != nil {
		return nil, failed
	}

	for _, container := range containers {
		if container.Name == name {
			return containerVariables(container.Container), container.Untrusted
		}
	}

	return nil, err
}

func containerVariables(container config.Container) []config.Variable {
	variables := make([]config.Variable, 0, len(container.Env)+len(container.Secrets))

	for _, name := range slices.Sorted(maps.Keys(container.Env)) {
		variables = append(variables, config.Variable{Name: name, Kind: config.KindValue, Value: container.Env[name]})
	}

	for i, file := range secretFiles(container) {
		secret := container.Secrets[slices.Sorted(maps.Keys(container.Secrets))[i]]
		variables = append(variables, config.Variable{Name: file, Kind: config.KindSecret, Secret: secret})
	}

	return variables
}

// describeVariable returns a variable's name, its kind and where its value comes from.
func describeVariable(variable config.Variable) []string {
	switch variable.Kind {
	case config.KindSecret:
		return []string{variable.Name, "secret", variable.Secret}
	case config.KindFile:
		text := fmt.Sprintf("%q using %s", variable.Template.Path, strings.Join(variable.Secrets(), ", "))

		return []string{variable.Name, "file", text}
	case config.KindValue:
	}

	return []string{variable.Name, "value", fmt.Sprintf("%q", variable.Value)}
}

func (a *App) where(_ context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("where"), args, "where TEXT", 1, 1)
	if err != nil {
		return 0, err
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	found, err := all(cfg)
	if err != nil {
		return 0, err
	}

	rows := [][]string{{"NAME", "SECRET", "KEPT IN"}}

	for _, user := range found {
		for _, name := range user.secrets {
			// A project can name a secret that the user has not defined.
			places := []string{"(not configured)"}
			if secret, found := cfg.Secrets[name]; found {
				places = placesOf(cfg, name, secret)
			}

			for _, place := range places {
				if contains(name, args[0]) || contains(place, args[0]) {
					rows = append(rows, []string{user.name, name, place})
				}
			}
		}
	}

	if len(rows) == 1 {
		a.print("Nothing uses " + fmt.Sprintf("%q", args[0]) + ".\n")

		return 0, nil
	}

	a.table(rows)

	return 0, nil
}

// placesOf describes every place a secret is kept, one for each environment.
func placesOf(cfg *config.Config, name string, secret config.Secret) []string {
	envs := secret.EnvironmentNames("")
	places := make([]string, 0, len(envs))

	for _, env := range envs {
		place, _ := cfg.Locate(name, env) // cannot fail, because the secret and environment exist

		text := place.String()
		if env != "" {
			text += " (" + env + ")"
		}

		places = append(places, text)
	}

	return places
}

func (a *App) check(ctx context.Context, opts options, args []string) (int, error) {
	var verbose bool

	flags := newFlags("check")
	envFlag(flags, &opts)
	timeoutFlag(flags, &opts)
	flags.BoolVar(&verbose, "v", false, "also list the secrets that can be read")

	args, err := a.parse(flags, args, "check [-v] [--env NAME] [--timeout TIME] [NAME...]", 0, -1)
	if err != nil {
		return 0, err
	}

	client, err := opts.open()
	if err != nil {
		return 0, err
	}

	// The time can be one of its own options, so this cannot start any sooner.
	ctx, stop := opts.limit(ctx)
	defer stop()

	results, err := client.Check(ctx, args...)
	if err != nil {
		return 0, canceled(ctx, fmt.Errorf("check: %w", err))
	}

	passed := true

	for _, result := range results {
		what := cmp.Or(result.Location, result.Secret)

		if result.Err != nil {
			a.failed(what, result.Err)

			passed = false
		} else if verbose {
			a.print("ok      " + what + "\n")
		}
	}

	if !passed {
		return 0, ErrCheck
	}

	return 0, nil
}

func (a *App) failed(what string, err error) {
	a.warn("FAILED  " + what + "\n        " + err.Error())
}

func contains(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}

// table writes rows in aligned columns.
func (a *App) table(rows [][]string) {
	const padding = 2

	writer := tabwriter.NewWriter(a.Stdout, 0, 0, padding, ' ', 0)
	for _, row := range rows {
		// Without its last cells, a short row would put the rows around it out of line.
		missing := strings.Repeat("\t", len(rows[0])-len(row))
		_, _ = fmt.Fprintln(writer, strings.Join(row, "\t")+missing)
	}

	_ = writer.Flush()
}
