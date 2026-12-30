package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/settings"
)

// starter is the configuration that credrun begins with. It is valid as it is. It has every
// password manager that credrun supports, none of them enabled.
func starter() string {
	var providers strings.Builder

	for _, driver := range drivers.All() {
		providers.WriteString("  # " + driver.Title + "\n  " + config.Quote(driver.Type) + ":\n    enabled: false\n")

		for _, setting := range driver.Settings {
			providers.WriteString("    " + setting.Name + ": # " + explain(setting) + "\n")
		}
	}

	return `# credrun configuration. It says where secrets are kept, and never holds any.

# The password managers that credrun supports. It uses only those that are enabled.
# To set one up: credrun provider configure NAME
providers:
` + providers.String() + `
# The provider of each secret that does not name one.
default_provider:

# Your secrets: a name for each, and its address with the provider.
# To add one: credrun secret add NAME --ref ADDRESS
secrets:

# What each program is given. To add one: credrun add PROGRAM --secret VARIABLE=SECRET
programs:
`
}

const projectStarter = `# The secrets that this project's programs need. This file is safe to commit: it has the
# names of secrets, never their values. Each person's own credrun configuration says where
# a secret such as github is kept.
#
# After a change, each person has to approve it with: credrun trust
programs:
  # gh:
  #   secrets:
  #     GH_TOKEN: github
  #   env:
  #     GH_HOST: github.com
`

var (
	errAlready = errors.New("nothing was changed (change it with: credrun edit)")
	errCreated = errors.New("the file already exists, and was not changed")
)

// setup creates the configuration file, or a project file.
func (a *App) setup(_ context.Context, opts options, args []string) (int, error) {
	var project bool

	flags := newFlags("init")
	flags.BoolVar(&project, "project", false, "create a project file in the current directory instead")

	if _, err := a.parse(flags, args, "init [--project]", 0, 0); err != nil {
		return 0, err
	}

	if project {
		return 0, create(config.ProjectFile, projectStarter)
	}

	return 0, create(opts.config, starter())
}

// create writes a new file. It is an error if the file exists.
func create(path, text string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%w: %s", errCreated, path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("create file: %w", err)
	}

	if err := atomicfile.Write(path, []byte(text)); err != nil {
		return fmt.Errorf("create file: %w", err)
	}

	return nil
}

// setting is an option of the form NAME=VALUE, before it is checked.
type setting struct {
	option string
	text   string
}

// settingList collects options of the form NAME=VALUE. The flag package shows the value in an
// error, and it could be a secret. So this accepts anything, and split checks it later.
type settingList []setting

func (l *settingList) option(flags *flag.FlagSet, name, usage string) {
	flags.Func(name, usage, func(text string) error {
		*l = append(*l, setting{option: "--" + name, text: text})

		return nil
	})
}

// split returns the name and value of an option. An error never has the value.
func (s setting) split() (name, value string, err error) {
	name, value, found := strings.Cut(s.text, "=")
	if !found || name == "" {
		return "", "", fmt.Errorf("%w: write %s as NAME=VALUE", ErrUsage, s.option)
	}

	return name, value, nil
}

// parseNamed parses a command that has one name.
func (a *App) parseNamed(flags *flag.FlagSet, args []string, synopsis string) (string, error) {
	names, err := a.parse(flags, args, synopsis, 1, 1)
	if err != nil {
		return "", err
	}

	// This can be a value without its option. It could be a secret, so do not show it.
	if names[0] == "" || strings.Contains(names[0], "=") {
		return "", fmt.Errorf("%w: credrun %s", ErrUsage, synopsis)
	}

	return names[0], nil
}

// change edits the text of the configuration file. It saves the result only if that is valid.
func change(path string, edit func(cfg *config.Config, data []byte) ([]byte, error)) error {
	cfg, err := settings.Load(path)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(cfg.Path)
	if err != nil {
		return fmt.Errorf("read configuration: %w", err)
	}

	if data, err = edit(cfg, data); err != nil {
		return err
	}

	updated, err := config.Parse(cfg.Path, data)
	if err == nil {
		err = drivers.Check(updated)
	}

	if err != nil {
		return fmt.Errorf("the new configuration would not be valid: %w", err)
	}

	if err := atomicfile.Write(cfg.Path, data); err != nil {
		return fmt.Errorf("update configuration: %w", err)
	}

	return nil
}

// secretLike matches the names that variables with secrets usually have.
var secretLike = regexp.MustCompile(`(?i)((TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE|CREDENTIALS?|KEY|COOKIE|DSN)|(^|_)(PAT|PWD|PASS|AUTH))$`)

// secretValue matches a web address with a password, and how well-known tokens begin.
var secretValue = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@|^(gh[pousr]_|github_pat_|glpat-|sk-|tskey-|xox[a-z]-|AKIA|ops_|hv[sbr]\.)`)

const addUsage = "add NAME [--run PROGRAM] [--secret VARIABLE=SECRET]... [--var VARIABLE=VALUE]..."

// add gives a program variables.
func (a *App) add(_ context.Context, opts options, args []string) (int, error) {
	var (
		run     string
		plain   bool
		secrets settingList
		values  settingList
	)

	flags := newFlags("add")
	flags.StringVar(&run, "run", "", "the `program` to start, and its first arguments, if NAME is not the program")
	secrets.option(flags, "secret", "give the program a secret, by its name in the configuration: `VARIABLE=SECRET`")
	values.option(flags, "var", "give the program a value that is not secret: `VARIABLE=VALUE`")
	flags.BoolVar(&plain, "plain", false, "allow --var for a variable with a name like a secret")

	program, err := a.parseNamed(flags, args, addUsage)
	if err != nil {
		return 0, err
	}

	words := strings.Fields(run)
	if len(secrets)+len(values)+len(words) == 0 {
		return 0, fmt.Errorf("%w: credrun %s", ErrUsage, addUsage)
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		if data, err = insertVariables(cfg, data, program, secrets, values, plain); err != nil {
			return nil, err
		}

		if len(words) == 0 {
			return data, nil
		}

		if data, err = config.InsertRun(data, program, words); err != nil {
			return nil, fmt.Errorf("add %s: %w", program, err)
		}

		return data, nil
	})
}

// insertVariables adds variables to a program. Each goes above the ones before it, so this
// starts with the last.
func insertVariables(
	cfg *config.Config, data []byte, program string, secrets, values settingList, plain bool,
) ([]byte, error) {
	insert := func(kind string, next setting, check func(setting) (string, string, error)) error {
		name, value, err := check(next)
		if err != nil {
			return err
		}

		if err = config.CheckVariableName(name); err != nil {
			return fmt.Errorf("add %s: %w", program, err)
		}

		data, err = config.InsertVariable(data, program, kind, name, value)
		if errors.Is(err, config.ErrExists) {
			return fmt.Errorf("%s already has %s, so %w", program, name, errAlready)
		}

		if err != nil {
			return fmt.Errorf("add %s: %w", name, err)
		}

		return nil
	}

	for _, next := range slices.Backward(values) {
		if err := insert("env", next, func(s setting) (string, string, error) { return plainValue(s, plain) }); err != nil {
			return nil, err
		}
	}

	for _, next := range slices.Backward(secrets) {
		if err := insert("secrets", next, func(s setting) (string, string, error) { return knownSecret(cfg, s) }); err != nil {
			return nil, err
		}
	}

	return data, nil
}

// knownSecret checks an option that gives a secret by its name. The name could be a value that
// the user typed by mistake, so no error has it.
func knownSecret(cfg *config.Config, next setting) (name, secret string, err error) {
	if name, secret, err = next.split(); err != nil {
		return "", "", err
	}

	if _, found := cfg.Secrets[secret]; !found {
		return "", "", fmt.Errorf("%w: %s %s needs the name of a secret in the configuration, never an address or a value "+
			"(to add one: credrun secret add)", ErrUsage, next.option, name)
	}

	return name, secret, nil
}

// plainValue checks an option that gives a value, which must not be a secret.
func plainValue(next setting, allow bool) (name, value string, err error) {
	if name, value, err = next.split(); err != nil {
		return "", "", err
	}

	if (secretLike.MatchString(name) || secretValue.MatchString(value)) && !allow {
		return "", "", fmt.Errorf("%w: %s looks like a secret, so nothing was added. Keep it in a password manager, and "+
			"use --secret. If it is not a secret, add --plain", ErrUsage, name)
	}

	return name, value, nil
}

func insertSecret(data []byte, name string, place config.Place) ([]byte, error) {
	var body []string
	if place.Provider != "" {
		body = append(body, "provider: "+config.Quote(place.Provider))
	}

	data, err := config.Insert(data, "secrets", name, append(body, "ref: "+config.Quote(place.Ref)))
	if err != nil {
		return nil, fmt.Errorf("add secret: %w", err)
	}

	return data, nil
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

func plainName(text string) string {
	return strings.Trim(notInName.ReplaceAllString(strings.ToLower(text), "-"), "-")
}
