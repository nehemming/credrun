#!/bin/sh
# Copies the 1Password SDK, without the part that credrun does not use: trim-sdk.sh DIRECTORY
#
# The SDK can connect through the 1Password app, or with a service account. The second way needs a
# WebAssembly program of 13 MB, and an engine to run it. credrun uses only the app, but the SDK
# chooses while it runs, so Go cannot leave the rest out by itself.
#
# DIRECTORY gets the copy, and credrun.mod: a go.mod that uses the copy, for "go build -modfile".
set -eu

module=github.com/1password/onepassword-sdk-go
# The only files that may use the second way, and only in functions that credrun does not call.
known='client_builder.go secrets.go'

# Go checks the download against go.sum.
go mod download "$module"
source=$(go list -m -f '{{.Dir}}' "$module")

# A new version of the SDK needs no change here, unless it uses the second way in more places.
found=$(cd "$source" && grep -l 'internal\.GetExtismCore' ./*.go | sed 's|^\./||' | LC_ALL=C sort | tr '\n' ' ')
if [ "$found" != "$known " ]; then
	echo "the 1Password SDK now uses its WebAssembly program in: $found" >&2
	echo "make sure that connecting through the app does not need it, and then change installer/trim-sdk.sh" >&2
	exit 1
fi

# The directory gets its name last, so that one with that name is always complete.
mkdir -p "$(dirname "$1")"
work=$(mktemp -d "$1.XXXXXX")
cp -R "$source" "$work/onepassword"
chmod -R u+w "$work/onepassword"

# If anything else needs what these files had, credrun does not compile.
rm "$work/onepassword/internal/wasm/core.wasm" "$work/onepassword/internal/imported.go"
cat >"$work/onepassword/internal/extism_core.go" <<'GO'
package internal

import "errors"

const messageLimit = 50 * 1024 * 1024

// GetExtismCore fails, because credrun is built without service accounts.
func GetExtismCore() (*CoreWrapper, error) {
	return nil, errors.New("this program can use 1Password only through its app")
}
GO

# The path is relative, so that the program does not contain the name of this directory.
cp go.mod "$work/credrun.mod"
cp go.sum "$work/credrun.sum"
go mod edit -replace "$module=./${1#"$PWD/"}/onepassword" "$work/credrun.mod"

mv "$work" "$1"
