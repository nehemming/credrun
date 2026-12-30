#!/bin/sh
# Makes the Windows installer: build-msi.sh PROGRAM ARCH VERSION SNAPSHOT
# GoReleaser runs this each time that it has built credrun.exe.
set -eu

program=$1 arch=$2 version=$3 snapshot=$4
output=$(dirname "$(dirname "$program")")/credrun-windows-amd64.msi

# wixl cannot make an installer for arm64, but Windows on arm64 runs this one.
[ "$arch" = amd64 ] || exit 0

if ! command -v wixl >/dev/null; then
	echo "no Windows installer, because this needs wixl 0.106 or later: brew install msitools" >&2
	# A release must have its installer. Any other build can do without.
	[ "$snapshot" = true ]
	exit
fi

wixl --arch x64 -D Version="$version" -D Program="$program" -o "$output" "$(dirname "$0")/credrun.wxs"

# "=-*" sets the variable for the computer, and takes the directory out again when credrun is
# uninstalled. wixl 0.106 reads Permanent="no" the wrong way round, and leaves it there.
msibuild "$output" -q "UPDATE \`Environment\` SET \`Name\` = '=-*PATH'"
