package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/dotenv"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/settings"
	"github.com/nehemming/credrun/internal/trust"
)

func (a *App) edit(ctx context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("edit"), args, "edit [EDITOR]", 0, 1)
	if err != nil {
		return 0, err
	}

	if _, err := os.Stat(opts.config); errors.Is(err, fs.ErrNotExist) {
		if err := atomicfile.Write(opts.config, []byte(starter())); err != nil {
			return 0, fmt.Errorf("create configuration: %w", err)
		}
	}

	// An editor can include arguments, such as "code --wait".
	var editor []string

	for _, choice := range append(args, os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi") {
		if editor = strings.Fields(choice); len(editor) > 0 {
			break
		}
	}

	cmd := exec.CommandContext(ctx, editor[0], append(editor[1:], opts.config)...) //nolint:gosec // the user's editor
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.Stdin, a.Stdout, a.Stderr

	// In an editor Ctrl-C is a command, so it must not end credrun.
	ignored := make(chan os.Signal, 1)

	signal.Notify(ignored, os.Interrupt)
	defer signal.Stop(ignored)

	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("run editor %s: %w", editor[0], err)
	}

	if _, err := settings.Load(opts.config); err != nil {
		return 0, fmt.Errorf("your changes are saved, but there is a mistake: %w", err)
	}

	return 0, nil
}

func (a *App) trust(ctx context.Context, _ options, args []string) (int, error) {
	var yes, revoke bool

	flags := newFlags("trust")
	flags.BoolVar(&yes, "yes", false, "approve without asking")
	flags.BoolVar(&revoke, "revoke", false, "withdraw approval")

	if _, err := a.parse(flags, args, "trust [--yes | --revoke]", 0, 0); err != nil {
		return 0, err
	}

	store, err := settings.TrustStore()
	if err != nil {
		return 0, err
	}

	if revoke {
		return 0, withdraw(store)
	}

	project, trusted, err := settings.Project()
	if err != nil {
		return 0, err
	}

	if project == nil {
		return 0, fmt.Errorf("%w: there is no %s here or in a directory above", ErrUsage, config.ProjectFile)
	}

	if trusted {
		return 0, nil
	}

	if !yes {
		a.summarize(project)

		// Without an answer, the answer is no.
		answer, _ := a.ask(ctx, "Approve this? A project can use these settings to run its own code with your secrets,\n"+
			"or to send them somewhere, so say yes only if you trust it. [y/N] ")
		if answer = strings.ToLower(answer); answer != "y" && answer != "yes" {
			return 0, fmt.Errorf("%w: nothing was approved", settings.ErrUntrusted)
		}
	}

	if err := store.Add(project.Path, project.Digest); err != nil {
		return 0, fmt.Errorf("record approval: %w", err)
	}

	return 0, nil
}

// withdraw removes the approval for the current directory. It works even if the project
// file is gone, or has a mistake.
func withdraw(store *trust.Store) error {
	path, dir, err := settings.ProjectPath()
	if err != nil {
		return err
	}

	if err := store.Remove(cmp.Or(path, filepath.Join(dir, config.ProjectFile))); err != nil {
		return fmt.Errorf("withdraw approval: %w", err)
	}

	return nil
}

// runsCode matches variables that commonly make a program run code or commands. There are
// others, so this only draws attention to these.
var runsCode = regexp.MustCompile(`^(PATH|HOME|SHELL|ENV|BASH_ENV|ZDOTDIR|IFS|(DYLD|LD|GIT|PYTHON|NODE|NPM|RUBY|PERL5?|JAVA|JDK|XDG|CREDRUN)_?.*|` +
	`.*(EDITOR|PAGER|BROWSER|VISUAL|ASKPASS|_OPTS|_OPTIONS|_COMMAND))$`)

// summarize shows what a project file asks for, with the text of its templates.
func (a *App) summarize(project *config.Project) {
	a.print(fmt.Sprintf("%q sets up:\n\n", project.Path))

	rows := [][]string{{"NAME", "GETS", "KIND", "VALUE"}}
	templates := map[string]string{}

	for _, name := range slices.Sorted(maps.Keys(project.Programs)) {
		if run := project.Programs[name].Run; len(run) > 0 {
			rows = append(rows, []string{name, "(program)", "runs", fmt.Sprintf("%q", run)})
		}

		for _, variable := range project.Programs[name].Variables {
			row := describeVariable(variable)
			if runsCode.MatchString(variable.Name) {
				row[1] += " (CAN RUN CODE)"
			}

			rows = append(rows, append([]string{name}, row...))

			if variable.Kind == config.KindFile {
				templates[variable.Template.Path] = variable.Template.Text
			}
		}
	}

	for _, name := range slices.Sorted(maps.Keys(project.Containers)) {
		container := project.Containers[name]
		rows = append(rows, []string{name, "(container)", "for", fmt.Sprintf("%q", containerTarget(container))})

		for _, variable := range containerVariables(container) {
			rows = append(rows, append([]string{name}, describeVariable(variable)...))
		}
	}

	a.table(rows)

	for _, path := range slices.Sorted(maps.Keys(templates)) {
		text := strings.ReplaceAll(strings.TrimSuffix(templates[path], "\n"), "\n", "\n  | ")
		a.print(fmt.Sprintf("\nTemplate %q:\n  | %s\n", path, printable(text)))
	}

	a.print("\n")
}

// aliasName matches the program names that can be an alias in every supported shell.
var aliasName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// aliasShells are the shells that accept the same form of alias.
func aliasShells() []string { return []string{"bash", "fish", "zsh"} }

// aliases prints aliases for the programs in the user's own file. It leaves out project
// files, because a shell would keep those aliases after leaving the project.
func (a *App) aliases(_ context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("aliases"), args, "aliases bash|fish|zsh", 1, 1)
	if err != nil {
		return 0, err
	}

	if !slices.Contains(aliasShells(), args[0]) {
		return 0, fmt.Errorf("%w: aliases supports bash, fish and zsh, not %q", ErrUsage, args[0])
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	names := slices.Collect(maps.Keys(cfg.Programs))
	if len(cfg.Containers) > 0 {
		names = append(names, dockerProgram)
	}

	slices.Sort(names)

	for _, name := range slices.Compact(names) {
		if aliasName.MatchString(name) {
			// All three shells accept this form.
			a.print(fmt.Sprintf("alias %s='credrun run %s'\n", name, name))
		}
	}

	return 0, nil
}

func (a *App) importFile(ctx context.Context, opts options, args []string) (int, error) {
	var source, item, name, program string

	flags := newFlags("import")
	flags.StringVar(&source, "provider", "", "the `provider` to store the item with, if it is not the default one")
	flags.StringVar(&item, "item", "", "the new `item`, in the form that its provider uses, such as secret/myapp")
	flags.StringVar(&name, "name", "", "the `name` that the new secrets' names begin with")
	flags.StringVar(&program, "program", "", "also set up this `program` to use the values")

	args, err := a.parse(flags, args, "import [--provider NAME] --item ITEM --name NAME [--program NAME] FILE", 1, 1)
	if err != nil {
		return 0, err
	}

	if item == "" || name == "" {
		return 0, fmt.Errorf("%w: import needs --item and --name", ErrUsage)
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	if source = cmp.Or(source, cfg.DefaultProvider); source == "" {
		return 0, fmt.Errorf("%w: choose a provider with --provider, because there is no default", ErrUsage)
	}

	fields, err := a.readFields(ctx, args[0])
	if err != nil {
		return 0, err
	}

	store, err := drivers.Open(cfg, source)
	if err != nil {
		return 0, err
	}

	creator, err := drivers.Creator(store, source)
	if err != nil {
		return 0, fmt.Errorf("import: %w", err)
	}

	// Make sure the configuration can be updated before storing anything.
	refs, err := creator.References(item, fields)
	if err != nil {
		return 0, fmt.Errorf("store item: %w", err)
	}

	secrets := make([]importedSecret, len(fields))
	for i, field := range fields {
		secrets[i] = importedSecret{
			variable: field.Name,
			name:     name + "-" + plainName(field.Name),
			place:    config.Place{Provider: source, Ref: refs[i]},
		}
	}

	updated, err := addImported(cfg.Path, program, secrets)
	if err != nil {
		return 0, err
	}

	if err := creator.Create(ctx, item, fields); err != nil {
		return 0, fmt.Errorf("store item: %w", err)
	}

	if err := atomicfile.Write(cfg.Path, updated); err != nil {
		return 0, fmt.Errorf("the item was stored, but the configuration was not updated: %w", err)
	}

	return 0, nil
}

// readFields reads a .env file, or standard input if path is "-".
func (a *App) readFields(ctx context.Context, path string) ([]provider.Field, error) {
	var (
		data []byte
		err  error
	)

	if path == "-" {
		data, err = interrupt.Wait(ctx, func() ([]byte, error) { return io.ReadAll(a.input) })
	} else {
		data, err = os.ReadFile(path) //nolint:gosec // the user names the file
	}

	if err != nil {
		return nil, fmt.Errorf("read .env file: %w", err)
	}

	entries, err := dotenv.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	var fields []provider.Field

	for _, entry := range entries {
		if entry.Value == "" {
			a.warn("credrun: skipped " + entry.Name + ", which is empty")

			continue
		}

		fields = append(fields, provider.Field{Name: entry.Name, Value: entry.Value})
	}

	if len(fields) == 0 {
		return nil, fmt.Errorf("%w: %s has no values to import", ErrUsage, path)
	}

	return fields, nil
}

type importedSecret struct {
	variable, name string
	place          config.Place
}

// addImported returns the text of the configuration file with the new secrets, and the
// program if there is one.
func addImported(path, program string, secrets []importedSecret) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the user's own configuration file
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}

	for _, secret := range slices.Backward(secrets) { // each goes above the ones before it
		if data, err = insertSecret(data, secret.name, secret.place); err != nil {
			return nil, err
		}
	}

	if program != "" {
		body := []string{"secrets:"}
		for _, secret := range secrets {
			body = append(body, "  "+config.Quote(secret.variable)+": "+config.Quote(secret.name))
		}

		if data, err = config.Insert(data, "programs", program, body); err != nil {
			return nil, fmt.Errorf("add program: %w", err)
		}
	}

	if _, err := config.Parse(path, data); err != nil {
		return nil, fmt.Errorf("the new configuration would not be valid: %w", err)
	}

	return data, nil
}

// ask shows a question and returns the user's answer. The error is [io.EOF] if there is
// nobody to answer.
func (a *App) ask(ctx context.Context, question string) (string, error) {
	a.print(question)

	line, err := interrupt.Wait(ctx, func() (string, error) { return a.input.ReadString('\n') })
	if line != "" && errors.Is(err, io.EOF) {
		err = nil
	}

	if err != nil {
		a.print("\n")

		return "", err
	}

	return strings.TrimSpace(line), nil
}
