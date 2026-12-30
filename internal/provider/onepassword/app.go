package onepassword

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	sdk "github.com/1password/onepassword-sdk-go"
)

var (
	// ErrSignature reports that the 1Password app's library may not be genuine.
	ErrSignature = errors.New("cannot be sure that this is from 1Password")

	errNotInstalled = errors.New("the 1Password app is not installed")
)

// App is how the helper reaches the 1Password app. Tests replace its functions.
type App struct {
	// FindLibrary returns the path of the library that the SDK will load.
	FindLibrary func() (string, error)
	// Verify checks who signed that library.
	Verify func(library string) error
	// NewClient opens an account with the SDK. The client holds an interface from the
	// SDK for each kind of request, so a test can return one that holds its own.
	NewClient func(ctx context.Context, account string) (*sdk.Client, error)
}

// NewApp returns the real 1Password app.
func NewApp() App {
	return App{FindLibrary: installedLibrary, Verify: verify, NewClient: newClient}
}

// connect opens an account. 1Password asks the user to approve.
func (a App) connect(ctx context.Context, account string) (*sdk.Client, error) {
	library, err := a.FindLibrary()
	if err != nil {
		return nil, err
	}

	// The SDK loads this library into the process without checking it.
	if err = a.Verify(library); err != nil {
		return nil, err
	}

	client, err := a.NewClient(ctx, account)
	if err != nil {
		return nil, fmt.Errorf("connect to the 1Password app: %w", err)
	}

	return client, nil
}

func newClient(ctx context.Context, account string) (*sdk.Client, error) {
	return sdk.NewClient(ctx, //nolint:wrapcheck // connect adds the context
		sdk.WithDesktopAppIntegration(account),
		sdk.WithIntegrationInfo("credrun", "v1"),
	)
}

// installedLibrary returns the path of the library that the SDK will load: the first of
// libraries that exists.
func installedLibrary() (string, error) {
	paths, err := libraries()
	if err != nil {
		return "", err
	}

	return findLibrary(paths)
}

func findLibrary(paths []string) (string, error) {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}

	return "", fmt.Errorf("%w in %s", errNotInstalled, filepath.Dir(paths[0]))
}
