package onepassword

import (
	"fmt"
	"os"
	"path"
)

// libraries returns where the library can be, in the order that the SDK looks.
func libraries() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}

	return []string{
		path.Join(home, `AppData\Local\1Password\op_sdk_ipc_client.dll`),
		`C:\Program Files\1Password\app\8\op_sdk_ipc_client.dll`,
		`C:\Program Files (x86)\1Password\app\8\op_sdk_ipc_client.dll`,
		path.Join(home, `AppData\Local\1Password\app\8\op_sdk_ipc_client.dll`),
	}, nil
}
