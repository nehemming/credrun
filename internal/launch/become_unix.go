//go:build unix

package launch

import "syscall"

// Become turns this process into another program. It is an [Exec].
func Become(path string, args, env []string) error {
	return syscall.Exec(path, args, env) //nolint:gosec,wrapcheck // it is the user's program, and Replace adds the context
}
