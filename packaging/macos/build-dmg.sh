#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Signs InCentru.app and puts it in a disk image beside a link to Applications. Runs on macOS.
#   build-dmg.sh <folder holding InCentru.app> <disk image to write>
#
# With a Developer ID certificate it signs for distribution and has Apple notarize the app:
#   APPLE_DEVELOPER_ID_P12           the certificate and key, a base64-encoded .p12
#   APPLE_DEVELOPER_ID_P12_PASSWORD  its password
#   APPLE_NOTARY_KEY                 an App Store Connect API key (.p8), base64-encoded
#   APPLE_NOTARY_KEY_ID, APPLE_NOTARY_ISSUER  that key's id and issuer
# Without them the app is signed ad hoc: it runs, after the owner allows it in
# System Settings > Privacy & Security.
set -eu

if [ $# -ne 2 ]; then
	echo "usage: $0 <folder holding InCentru.app> <out.dmg>" >&2
	exit 2
fi
src=$1
out=$2
app=$src/InCentru.app
work=$(mktemp -d)
trap 'rm -rf "$work"; [ -n "${keychain:-}" ] && security delete-keychain "$keychain" 2>/dev/null || true' EXIT

if [ -n "${APPLE_DEVELOPER_ID_P12:-}" ]; then
	keychain=$work/signing.keychain-db
	password=$(openssl rand -hex 16)
	printf '%s' "$APPLE_DEVELOPER_ID_P12" | base64 -d >"$work/cert.p12"
	security create-keychain -p "$password" "$keychain"
	security set-keychain-settings -lut 3600 "$keychain"
	security unlock-keychain -p "$password" "$keychain"
	security import "$work/cert.p12" -k "$keychain" -P "${APPLE_DEVELOPER_ID_P12_PASSWORD:-}" -T /usr/bin/codesign
	security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$keychain" >/dev/null
	security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')
	identity=$(security find-identity -v -p codesigning "$keychain" | sed -n 's/.*"\(Developer ID Application:.*\)".*/\1/p' | head -n 1)
	for program in "$app"/Contents/MacOS/*; do
		codesign --force --options runtime --timestamp --keychain "$keychain" -s "$identity" "$program"
	done
	codesign --force --options runtime --timestamp --keychain "$keychain" -s "$identity" "$app"
	if [ -n "${APPLE_NOTARY_KEY:-}" ]; then
		printf '%s' "$APPLE_NOTARY_KEY" | base64 -d >"$work/notary.p8"
		ditto -c -k --keepParent "$app" "$work/InCentru.zip"
		xcrun notarytool submit "$work/InCentru.zip" --wait \
			--key "$work/notary.p8" --key-id "$APPLE_NOTARY_KEY_ID" --issuer "$APPLE_NOTARY_ISSUER"
		xcrun stapler staple "$app"
	fi
else
	for program in "$app"/Contents/MacOS/*; do
		codesign --force -s - "$program"
	done
	codesign --force -s - "$app"
fi

mkdir "$work/dmg"
cp -R "$app" "$work/dmg/"
ln -s /Applications "$work/dmg/Applications"
if [ -z "${identity:-}" ]; then
	cat >"$work/dmg/Open incentru the first time.txt" <<'TEXT'
Open incentru the first time

This copy of incentru is not signed by Apple, so macOS asks before it opens it the first time.

1. Drag InCentru to Applications.
2. In Applications, right-click InCentru and choose Open, then Open again.

If macOS only offers to move it to the Bin, open System Settings > Privacy & Security, scroll
to the message about InCentru and click Open Anyway.

macOS remembers your choice: from then on InCentru opens as any other app.
TEXT
fi
rm -f "$out"
hdiutil create -volname InCentru -srcfolder "$work/dmg" -format UDZO -ov "$out"
if [ -n "${identity:-}" ]; then
	codesign --force --timestamp --keychain "$keychain" -s "$identity" "$out"
fi
