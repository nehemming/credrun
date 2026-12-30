// Package drivers lists the password managers that credrun supports. They are compiled in:
// nothing can add one at run time.
package drivers

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/paths"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/aws"
	"github.com/nehemming/credrun/internal/provider/azure"
	"github.com/nehemming/credrun/internal/provider/google"
	"github.com/nehemming/credrun/internal/provider/keeper"
	"github.com/nehemming/credrun/internal/provider/onepassword"
	"github.com/nehemming/credrun/internal/provider/vault"
)

// ErrProvider reports a provider that cannot do what was asked.
var ErrProvider = errors.New("provider")

// All returns the drivers, in the order in which people would look for their names.
func All() []provider.Driver {
	return []provider.Driver{
		aws.Driver(), azure.Driver(), google.Driver(), keeper.Driver(), onepassword.Driver(), vault.Driver(),
	}
}

// Find returns the driver of this type.
func Find(kind string) (provider.Driver, error) {
	var types []string

	for _, driver := range All() {
		if driver.Type == kind {
			return driver, nil
		}

		types = append(types, driver.Type)
	}

	return provider.Driver{}, fmt.Errorf("%w: type %q is not one that credrun supports: %s",
		ErrProvider, kind, strings.Join(types, ", "))
}

// Check reports a provider in the configuration with a setting that is wrong or missing. One that is
// not enabled can still have settings missing.
func Check(cfg *config.Config) error {
	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		var err error

		if configured := cfg.Providers[name]; configured.Disabled {
			_, err = check(name, configured)
		} else {
			_, err = Open(cfg, name)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// Open returns the provider that has this name in the configuration. It has to be enabled.
func Open(cfg *config.Config, name string) (provider.Provider, error) {
	configured, found := cfg.Providers[name]
	if !found {
		return nil, fmt.Errorf("%w %q is not in the providers section of %s", ErrProvider, name, cfg.Path)
	}

	if configured.Disabled {
		return nil, fmt.Errorf("%w %q is not enabled (set it up with: credrun provider configure %s)", ErrProvider, name, name)
	}

	driver, err := check(name, configured)
	if err != nil {
		return nil, err
	}

	state, err := paths.State("login-" + name + ".json")
	if err != nil {
		return nil, fmt.Errorf("provider %q: %w", name, err)
	}

	source, err := driver.New(provider.Settings{Values: configured.Settings, State: state})
	if err != nil {
		return nil, fmt.Errorf("provider %q: %w", name, err)
	}

	return source, nil
}

func check(name string, configured config.Provider) (provider.Driver, error) {
	driver, err := Find(configured.Type)
	if err == nil {
		err = checkSettings(driver, configured)
	}

	if err != nil {
		return provider.Driver{}, fmt.Errorf("provider %q: %w", name, err)
	}

	return driver, nil
}

func checkSettings(driver provider.Driver, configured config.Provider) error {
	values := configured.Settings
	names := make([]string, len(driver.Settings))

	for i, setting := range driver.Settings {
		names[i] = setting.Name

		if setting.Needed && !configured.Disabled && values[setting.Name] == "" {
			return fmt.Errorf("%w: %s needs %s, %s", provider.ErrSettings, driver.Type, setting.Name, setting.Describe)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !slices.Contains(names, name) {
			return fmt.Errorf("%w: %s has no setting %q, only: %s",
				provider.ErrSettings, driver.Type, name, strings.Join(names, ", "))
		}
	}

	return nil
}

// Creator returns the provider's way to store new items, if it has one.
func Creator(source provider.Provider, name string) (provider.Creator, error) {
	creator, ok := source.(provider.Creator)
	if !ok {
		return nil, fmt.Errorf("%w %q cannot store items", ErrProvider, name)
	}

	return creator, nil
}

// Authenticator returns the provider's way to log in, if it needs one.
func Authenticator(source provider.Provider, name string) (provider.Authenticator, error) {
	login, ok := source.(provider.Authenticator)
	if !ok {
		return nil, fmt.Errorf("%w %q does not need credrun to log in", ErrProvider, name)
	}

	return login, nil
}
