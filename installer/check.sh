#!/bin/sh
# Makes sure that a program has nothing in it that it does not need: check.sh PROGRAM SYSTEM
set -eu

fail() {
	echo "$1: $2" >&2
	exit 1
}

if go version -m "$1" | grep -q github.com/tetratelabs/wazero; then
	fail "$1" "has the part of the 1Password SDK that trim-sdk.sh leaves out"
fi

# A program for macOS always names the functions of Apple's that it uses.
if [ "$2" = linux ] && go tool nm "$1" >/dev/null 2>&1; then
	fail "$1" "has debug information"
fi

# This is above the size of today, to find a dependency that brings something large.
size=$(wc -c <"$1")
if [ "$size" -gt 14000000 ]; then
	fail "$1" "is $size bytes, which is more than 14 MB"
fi
