#!/bin/sh
# Signs a program for macOS: sign-macos.sh PROGRAM IS_SNAPSHOT
#
# The hardened runtime makes macOS ignore variables such as DYLD_LIBRARY_PATH, which could load
# other code into credrun. A snapshot gets a signature without an identity, which needs no Apple
# account. A release is signed with our certificate from Apple, and then checked by Apple, because
# macOS blocks a downloaded program without that.
set -eu

program=$1 snapshot=$2
entitlements=cmd/credrun/credrun.entitlements

if [ "$snapshot" = false ]; then
	: "${APPLE_CERTIFICATE_P12:?is needed to sign a release}"
	: "${APPLE_CERTIFICATE_PASSWORD:?is needed to sign a release}"
	: "${APPLE_API_ISSUER_ID:?is needed for Apple to check a release}"
	: "${APPLE_API_KEY_ID:?is needed for Apple to check a release}"
	: "${APPLE_API_KEY:?is needed for Apple to check a release}"

	# rcodesign reads these from files. Only this user can read them, and they do not stay.
	umask 077
	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	trap 'exit 1' HUP INT TERM
	printf '%s' "$APPLE_CERTIFICATE_P12" | base64 -d >"$work/certificate.p12"
	printf '%s' "$APPLE_CERTIFICATE_PASSWORD" >"$work/password"
	printf '%s\n' "$APPLE_API_KEY" >"$work/key.p8"
	"$TOOLS/rcodesign/rcodesign" encode-app-store-connect-api-key --output-path "$work/key.json" \
		"$APPLE_API_ISSUER_ID" "$APPLE_API_KEY_ID" "$work/key.p8"

	# This turns on the hardened runtime, and refuses any certificate but a Developer ID from Apple.
	"$TOOLS/rcodesign/rcodesign" sign --for-notarization --binary-identifier credrun \
		--entitlements-xml-file "$entitlements" \
		--p12-file "$work/certificate.p12" --p12-password-file "$work/password" "$program"

	# Apple takes a zip file, and remembers the program in it. The program itself does not change.
	zip -q -j "$work/credrun.zip" "$program"
	"$TOOLS/rcodesign/rcodesign" notary-submit --api-key-file "$work/key.json" \
		--wait --max-wait-seconds 1800 "$work/credrun.zip"

# The Makefile sets CROSS_CC for a full snapshot, which is signed the same way on any computer.
elif [ -n "${CROSS_CC:-}" ]; then
	"$TOOLS/rcodesign/rcodesign" sign --code-signature-flags runtime --binary-identifier credrun \
		--entitlements-xml-file "$entitlements" "$program"
else
	codesign --force --sign - --identifier credrun --options runtime --entitlements "$entitlements" "$program"
fi
