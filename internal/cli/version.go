package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/release"
	"github.com/nehemming/credrun/internal/settings"
)

// version shows which build this is.
func (a *App) version(_ context.Context, _ options, args []string) (int, error) {
	if _, err := a.parse(newFlags("version"), args, "version", 0, 0); err != nil {
		return 0, err
	}

	checksum, err := ownChecksum()
	if err != nil {
		return 0, err
	}

	a.print(fmt.Sprintf("credrun %s\ncommit  %s\nsha256  %s\nbuilt   %s %s/%s\n",
		a.Version, a.Commit, checksum, runtime.Version(), runtime.GOOS, runtime.GOARCH))

	return 0, nil
}

// verify compares this copy with the release on GitHub that has its version.
func (a *App) verify(ctx context.Context, _ options, args []string) (int, error) {
	if _, err := a.parse(newFlags("verify"), args, "verify", 0, 0); err != nil {
		return 0, err
	}

	checksum, err := ownChecksum()
	if err != nil {
		return 0, err
	}

	name := release.FileName(runtime.GOOS, runtime.GOARCH)
	if err := release.Verify(ctx, a.Releases, a.Version, name, checksum); err != nil {
		return 0, fmt.Errorf("verify: %w", err)
	}

	return 0, nil
}

// requireRelease stops a released copy that is not the published one. A copy that was not
// built for a release has nothing to compare with, so it is not checked.
func (a *App) requireRelease(ctx context.Context) error {
	if !a.Official {
		return nil
	}

	ctx, stop := interrupt.Context(ctx)
	defer stop()

	checksum, err := ownChecksum()
	if err != nil {
		return err
	}

	record, err := settings.CheckRecord()
	if err != nil {
		return fmt.Errorf("check this copy: %w", err)
	}

	err = release.Require(ctx, a.Releases, record, release.Copy{
		Version: a.Version, Name: release.FileName(runtime.GOOS, runtime.GOARCH), Checksum: checksum,
	})

	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx) //nolint:wrapcheck // Run looks for this cause
	case errors.Is(err, release.ErrUnavailable):
		return fmt.Errorf("%w (the first time a version runs, it needs the internet to check itself)", err)
	case err != nil:
		return fmt.Errorf("check this copy: %w", err)
	}

	return nil
}

func ownChecksum() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find credrun: %w", err)
	}

	checksum, err := release.Checksum(path)
	if err != nil {
		return "", fmt.Errorf("calculate checksum: %w", err)
	}

	return checksum, nil
}
