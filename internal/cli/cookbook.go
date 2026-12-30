package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/settings"
)

// guides is where each password manager has a page.
const guides = "https://github.com/nehemming/credrun/blob/main/docs/providers/"

// named is a password manager, with the name that the configuration has for it.
type named struct {
	name   string
	driver provider.Driver
}

// loadOptional reads the configuration for a command that also works without one.
func loadOptional(path string) (*config.Config, error) {
	cfg, err := settings.Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &config.Config{Path: path}, nil
	}

	return cfg, err
}

// findDriver returns the provider of this name in the configuration, or else the type of this name.
func findDriver(cfg *config.Config, name string) (named, error) {
	kind := name
	if configured, found := cfg.Providers[name]; found {
		kind = configured.Type
	}

	driver, err := drivers.Find(kind)

	return named{name, driver}, err
}

// chooseDriver is findDriver with the configuration at path, if there is one.
func chooseDriver(path, name string) (named, error) {
	cfg, err := loadOptional(path)
	if err != nil {
		return named{}, err
	}

	return findDriver(cfg, name)
}

// cookbook shows every command that it takes to add a secret. Without a name, it does that for the
// providers that are enabled, or for every type if there are none.
func (a *App) cookbook(_ context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("cookbook"), args, "cookbook [PROVIDER]", 0, 1)
	if err != nil {
		return 0, err
	}

	cfg, err := loadOptional(opts.config)
	if err != nil {
		return 0, err
	}

	if len(args) == 0 {
		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			if !cfg.Providers[name].Disabled {
				args = append(args, name)
			}
		}
	}

	if len(args) == 0 {
		for _, driver := range drivers.All() {
			args = append(args, driver.Type)
		}
	}

	for i, name := range args {
		found, err := findDriver(cfg, name)
		if err != nil {
			return 0, err
		}

		if i > 0 {
			a.print("\n")
		}

		a.print(recipe(found))
	}

	return 0, nil
}

// recipe is the text about one password manager.
func recipe(from named) string {
	example := from.driver.Recipe

	configure := "credrun provider configure " + from.name
	if from.name != from.driver.Type {
		configure += " --type " + from.driver.Type
	}

	for _, setting := range example.Settings {
		configure += " --set " + shellWord(setting)
	}

	login := "# there is no login: it asks you each time"
	if example.Login != "" {
		login = strings.ReplaceAll(example.Login, "NAME", from.name)
	}

	return fmt.Sprintf(`%s (%s)

  Store the secret:
    %s

  Set it up, only once, and log in:
    %s
    %s

  Name the secret, and say where it is kept. This is %s:
    %s

  Give it to a program, and try it:
    credrun add psql --secret PGPASSWORD=database
    credrun check -v psql
    credrun psql

  The form of an address: %s
  More: %s%s.md
`, from.driver.Title, from.name, example.Store, configure, login, example.Means, secretCommand("database", from),
		from.driver.Address, guides, from.driver.Type)
}

func secretCommand(secret string, from named) string {
	return "credrun secret add " + secret + " --provider " + from.name + ` --ref "` + from.driver.Recipe.Ref + `"`
}

// secretExamples are for the help of "credrun secret add".
func secretExamples() string {
	var text strings.Builder

	for _, driver := range drivers.All() {
		text.WriteString("  " + secretCommand("NAME", named{driver.Type, driver}) + "\n")
	}

	return text.String() + "\n\"credrun cookbook\" shows every step.\n"
}

// shellWord puts quotes around a word with a space in it.
func shellWord(word string) string {
	if strings.Contains(word, " ") {
		return `"` + word + `"`
	}

	return word
}
