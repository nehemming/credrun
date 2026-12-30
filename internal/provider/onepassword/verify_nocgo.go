//go:build unix && !cgo

package onepassword

import "fmt"

// verify refuses every library, because the SDK cannot use one in this build.
func verify(path string) error {
	return fmt.Errorf("%w: %s: this program has to be built with cgo", ErrSignature, path)
}
