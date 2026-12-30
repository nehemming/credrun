#!/bin/sh
# Signs a program for macOS: sign-macos.sh PROGRAM
#
# The hardened runtime makes macOS ignore variables such as DYLD_LIBRARY_PATH, which could load
# other code into credrun. This signature has no identity, so it needs no Apple account.
set -eu

entitlements=cmd/credrun/credrun.entitlements

# The Makefile sets CROSS_CC for a release, which is signed the same way on any computer.
if [ -n "${CROSS_CC:-}" ]; then
	"$TOOLS/rcodesign/rcodesign" sign --code-signature-flags runtime --binary-identifier credrun \
		--entitlements-xml-file "$entitlements" "$1"
else
	codesign --force --sign - --identifier credrun --options runtime --entitlements "$entitlements" "$1"
fi
