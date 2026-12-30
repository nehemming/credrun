#!/bin/sh
# A C compiler for another system: cc.sh TARGET ARGUMENTS. The Makefile sets TOOLS.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
target=$1
shift

case $target in
*-macos.*) exec "$TOOLS/zig/zig" cc -target "$target" -F"$here/macos" -L"$here/macos" "$@" ;;
*) exec "$TOOLS/zig/zig" cc -target "$target" "$@" ;;
esac
