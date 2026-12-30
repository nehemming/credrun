package azure

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// openBrowser asks Windows to open an address, which does not run another program to do it.
func openBrowser(address string) error {
	text, err := windows.UTF16PtrFromString(address)
	if err != nil {
		return fmt.Errorf("open address: %w", err)
	}

	if err := windows.ShellExecute(0, nil, text, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("open address: %w", err)
	}

	return nil
}
