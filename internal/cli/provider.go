package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/settings"
)

// errNoToken reports a login without a token.
var errNoToken = errors.New("there was no token, and nothing was changed")

func providerCommands() []command {
	return []command{
		{name: "ls", about: "list the password managers, and which are enabled", run: (*App).listProviders},
		{
			name: "configure", args: "NAME", about: "set up a password manager, and enable it",
			run: cancellable((*App).configure), suggest: (*completer).providers,
		},
		{
			name: "enable", args: "NAME", about: "turn a password manager on, with the settings that it has",
			run: (*App).enable, suggest: (*completer).providers,
		},
		{
			name: "disable", args: "NAME", about: "turn a password manager off, and keep its settings",
			run: (*App).disable, suggest: (*completer).enabledProviders,
		},
		{
			name: "default", args: "NAME", about: "choose the provider of secrets that do not name one",
			run: (*App).defaultProvider, suggest: (*completer).enabledProviders,
		},
		{
			name: "login", args: "NAME", about: "give credrun access, for a password manager that needs it",
			run: (*App).login, suggest: (*completer).enabledProviders,
		},
		{name: "types", about: "list the settings of each type, and the form of an address", run: (*App).providerTypes},
	}
}

// configure sets up a provider and enables it. Without --set, it asks for each setting.
func (a *App) configure(ctx context.Context, opts options, args []string) (int, error) {
	const synopsis = "provider configure NAME [--type TYPE] [--set SETTING=VALUE]... [--default]"

	var (
		kind      string
		isDefault bool
		given     settingList
	)

	flags := newFlags("provider configure")
	flags.StringVar(&kind, "type", "", "the `type`, from credrun provider types, if NAME is not one")
	given.option(flags, "set", "a setting that the type has, so that nothing is asked: `SETTING=VALUE`")
	flags.BoolVar(&isDefault, "default", false, "make it the default provider, as the first one always is")

	name, err := a.parseNamed(flags, args, synopsis)
	if err != nil {
		return 0, err
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		current, found := cfg.Providers[name]
		if found && kind != "" && kind != current.Type {
			return nil, fmt.Errorf("%w: %s has the type %s already. Use another name", ErrUsage, name, current.Type)
		}

		driver, err := drivers.Find(cmp.Or(kind, current.Type, name))
		if err != nil {
			return nil, err
		}

		answers, err := a.settings(ctx, driver, current.Settings, given)
		if err != nil {
			return nil, err
		}

		if !found && driver.Type != name {
			answers = slices.Insert(answers, 0, answer{"type", driver.Type})
		}

		if data, err = setProvider(data, name, true, answers); err != nil {
			return nil, err
		}

		if isDefault || needsDefault(cfg) {
			return setDefault(data, name)
		}

		return data, nil
	})
}

// needsDefault reports whether the next provider that is enabled becomes the default.
func needsDefault(cfg *config.Config) bool {
	return cfg.DefaultProvider == "" || cfg.Providers[cfg.DefaultProvider].Disabled
}

// answer is the value of a provider's setting.
type answer struct{ name, value string }

// settings returns what the user gave with --set, or else asks for each setting.
func (a *App) settings(
	ctx context.Context, driver provider.Driver, current map[string]string, given settingList,
) ([]answer, error) {
	var answers []answer

	for _, next := range given {
		name, value, err := next.split()
		if err != nil {
			return nil, err
		}

		answers = append(answers, answer{name, value})
	}

	if len(given) == 0 {
		for _, setting := range driver.Settings {
			question := setting.Name + ", " + explain(setting)
			if old := current[setting.Name]; old != "" {
				question += " [" + printable(old) + "]"
			}

			value, err := a.ask(ctx, question+": ")
			if ignoreEnd(err) != nil {
				return nil, err
			}

			if value != "" {
				answers = append(answers, answer{setting.Name, value})
			}
		}
	}

	for _, next := range answers {
		if secretValue.MatchString(next.value) {
			return nil, fmt.Errorf("%w: %s looks like it has a secret in it, so nothing was changed", ErrUsage, next.name)
		}
	}

	return answers, nil
}

// explain says what a setting is for.
func explain(setting provider.Setting) string {
	if setting.Needed {
		return setting.Describe
	}

	return setting.Describe + " (optional)"
}

// setProvider changes a provider in the configuration, or adds it.
func setProvider(data []byte, name string, enabled bool, answers []answer) ([]byte, error) {
	var err error

	// A new setting goes above the ones before it, so this starts with the last.
	for _, next := range slices.Backward(answers) {
		if data, err = config.Set(data, config.Quote(next.value), "providers", name, next.name); err != nil {
			return nil, fmt.Errorf("set up provider: %w", err)
		}
	}

	if data, err = config.Set(data, strconv.FormatBool(enabled), "providers", name, "enabled"); err != nil {
		return nil, fmt.Errorf("set up provider: %w", err)
	}

	return data, nil
}

func (a *App) enable(_ context.Context, opts options, args []string) (int, error) {
	return a.toggle(opts, args, "provider enable", true)
}

func (a *App) disable(_ context.Context, opts options, args []string) (int, error) {
	return a.toggle(opts, args, "provider disable", false)
}

// toggle enables a provider with the settings that it has, or disables it and keeps them.
func (a *App) toggle(opts options, args []string, command string, enabled bool) (int, error) {
	args, err := a.parse(newFlags(command), args, command+" NAME", 1, 1)
	if err != nil {
		return 0, err
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		if _, found := cfg.Providers[args[0]]; !found {
			return nil, fmt.Errorf("%w %q is not in the providers section of %s", drivers.ErrProvider, args[0], cfg.Path)
		}

		if data, err = setProvider(data, args[0], enabled, nil); err != nil {
			return nil, err
		}

		if enabled && needsDefault(cfg) {
			return setDefault(data, args[0])
		}

		return data, nil
	})
}

func (a *App) listProviders(_ context.Context, opts options, args []string) (int, error) {
	if _, err := a.parse(newFlags("provider ls"), args, "provider ls", 0, 0); err != nil {
		return 0, err
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	yes := map[bool]string{true: "yes", false: "no"}
	rows := [][]string{{"NAME", "TYPE", "ENABLED", "DEFAULT"}}

	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		configured := cfg.Providers[name]
		rows = append(rows, []string{name, configured.Type, yes[!configured.Disabled], yes[name == cfg.DefaultProvider]})
	}

	a.table(rows)

	return 0, nil
}

func setDefault(data []byte, name string) ([]byte, error) {
	data, err := config.Set(data, config.Quote(name), "default_provider")
	if err != nil {
		return nil, fmt.Errorf("set default provider: %w", err)
	}

	return data, nil
}

func (a *App) defaultProvider(_ context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("provider default"), args, "provider default NAME", 1, 1)
	if err != nil {
		return 0, err
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		if _, err := drivers.Open(cfg, args[0]); err != nil {
			return nil, err
		}

		return setDefault(data, args[0])
	})
}

// login gives a provider the token that its password manager made for credrun.
func (a *App) login(ctx context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("provider login"), args, "provider login NAME", 1, 1)
	if err != nil {
		return 0, err
	}

	cfg, err := settings.Load(opts.config)
	if err != nil {
		return 0, err
	}

	source, err := drivers.Open(cfg, args[0])
	if err != nil {
		return 0, err
	}

	authenticator, err := drivers.Authenticator(source, args[0])
	if err != nil {
		return 0, err
	}

	ctx, stop := interrupt.Context(ctx)
	defer stop()

	token, err := a.ask(ctx, "One-time token: ")
	if ctx.Err() != nil {
		return 0, context.Cause(ctx) //nolint:wrapcheck // Run looks for this cause
	}

	if token == "" {
		return 0, errors.Join(errNoToken, ignoreEnd(err))
	}

	if err := authenticator.Login(ctx, token); err != nil {
		return 0, fmt.Errorf("provider %q: %w", args[0], err)
	}

	return 0, nil
}

func ignoreEnd(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}

	return err
}

func (a *App) providerTypes(_ context.Context, _ options, args []string) (int, error) {
	if _, err := a.parse(newFlags("provider types"), args, "provider types", 0, 0); err != nil {
		return 0, err
	}

	for i, driver := range drivers.All() {
		if i > 0 {
			a.print("\n")
		}

		a.print(driver.Type + "  (" + driver.Title + ")\n  address: " + driver.Address + "\n")

		for _, setting := range driver.Settings {
			a.print("  " + setting.Name + ": " + explain(setting) + "\n")
		}
	}

	return 0, nil
}

func (a *App) addSecret(_ context.Context, opts options, args []string) (int, error) {
	const synopsis = "secret add NAME --ref ADDRESS [--provider NAME]"

	var ref, source string

	flags := newFlags("secret add")
	flags.StringVar(&ref, "ref", "", "the `address` of the secret with its provider, never its value")
	flags.StringVar(&source, "provider", "", "the `name` of the provider, if it is not the default one")

	name, err := a.parseNamed(flags, args, synopsis)
	if err != nil {
		return 0, err
	}

	// Some password managers copy an address with quotes around it.
	if ref = strings.Trim(ref, `"'`); ref == "" {
		return 0, fmt.Errorf("%w: credrun %s", ErrUsage, synopsis)
	}

	if secretValue.MatchString(ref) {
		return 0, fmt.Errorf("%w: --ref looks like the secret itself, so nothing was added. It needs the address", ErrUsage)
	}

	return 0, change(opts.config, func(cfg *config.Config, data []byte) ([]byte, error) {
		used := cmp.Or(source, cfg.DefaultProvider)
		if used == "" {
			return nil, fmt.Errorf("%w: choose a provider with --provider, because there is no default "+
				"(to set one up: credrun provider configure)", ErrUsage)
		}

		chosen, err := drivers.Open(cfg, used)
		if err != nil {
			return nil, err
		}

		if err := chosen.CheckReference(ref); err != nil {
			return nil, fmt.Errorf("provider %q: %w", used, err)
		}

		return insertSecret(data, name, config.Place{Provider: source, Ref: ref})
	})
}
