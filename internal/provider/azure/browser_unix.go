//go:build unix

package azure

import (
	"fmt"
	"os/exec"
	"runtime"
)

// openBrowser opens an address with the system's own program. It does not look for that in PATH,
// where another program could take its place and show a false page to sign in on.
func openBrowser(address string) error {
	program := "/usr/bin/xdg-open"
	if runtime.GOOS == "darwin" {
		program = "/usr/bin/open"
	}

	// This does not end with the context, because that could close the user's browser.
	if err := exec.Command(program, address).Run(); err != nil { //nolint:gosec,noctx // the address is credrun's own
		return fmt.Errorf("%s: %w", program, err)
	}

	return nil
}
