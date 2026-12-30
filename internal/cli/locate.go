package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// configLocation prints the path of the configuration file, even if there is none yet.
func (a *App) configLocation(_ context.Context, opts options, args []string) (int, error) {
	if _, err := a.parse(newFlags("config location"), args, "config location", 0, 0); err != nil {
		return 0, err
	}

	path, err := filepath.Abs(opts.config)
	if err != nil {
		return 0, fmt.Errorf("find configuration: %w", err)
	}

	a.print(path + "\n")

	return 0, nil
}

// configShow prints the configuration file as it is, even if there is a mistake in it.
func (a *App) configShow(_ context.Context, opts options, args []string) (int, error) {
	if _, err := a.parse(newFlags("config show"), args, "config show", 0, 0); err != nil {
		return 0, err
	}

	data, err := os.ReadFile(opts.config)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("%w (set up credrun with: credrun init)", err)
	}

	if err != nil {
		return 0, fmt.Errorf("read configuration: %w", err)
	}

	a.print(string(data))

	return 0, nil
}
