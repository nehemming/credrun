#!/bin/sh
# Downloads what builds a release into a new directory: tools.sh DIRECTORY
# Zig compiles C for macOS and Linux on any computer, and rcodesign signs programs for macOS.
set -eu

zig=0.17.1 rcodesign=0.29.0

case $(uname -s)-$(uname -m) in
Linux-x86_64)
	zig_host=x86_64-linux zig_sum=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
	sign_host=x86_64-unknown-linux-musl sign_sum=dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002 ;;
Linux-aarch64)
	zig_host=aarch64-linux zig_sum=a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795
	sign_host=aarch64-unknown-linux-musl sign_sum=4af92c87ddf52f5f2d1258a3b4e56c7dcb8f1b2468df744976c5f139e031961f ;;
Darwin-arm64)
	zig_host=aarch64-macos zig_sum=75f1bc7a1e9852f17ec9a0c1895f767c4ec56d46bc8a834920eece1d0359dd8d
	sign_host=macos-universal sign_sum=d98372d5524226ccf9dc0eda03d4e4f5826182dabb2fc3f2bd303ed9113a748d ;;
*)
	echo "a release can be built only on Linux, or on a Mac with Apple silicon" >&2
	exit 1 ;;
esac

# The directory gets its name last, so that one with that name is always complete.
mkdir -p "$(dirname "$1")"
work=$(mktemp -d "$1.XXXXXX")

# get URL CHECKSUM NAME
get() {
	curl --silent --show-error --fail --location --output "$work/$3.archive" "$1"
	echo "$2  $work/$3.archive" | shasum -a 256 -c - >/dev/null
	mkdir "$work/$3"
	tar -xf "$work/$3.archive" -C "$work/$3" --strip-components=1
}

get "https://ziglang.org/download/$zig/zig-$zig_host-$zig.tar.xz" "$zig_sum" zig
get "https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign/$rcodesign/apple-codesign-$rcodesign-$sign_host.tar.gz" "$sign_sum" rcodesign

mv "$work" "$1"
