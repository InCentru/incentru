#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Signs a Windows program with the code-signing certificate in WINDOWS_SIGN_PFX (the .pfx file,
# base64-encoded) and its password in WINDOWS_SIGN_PASSWORD, using osslsigncode. Without a
# certificate it does nothing, and the program stays unsigned. Files that are not .exe are left
# alone, so it can run on every build output.
#   sign.sh <file>
set -eu

file=$1
case $file in
*.exe) ;;
*) exit 0 ;;
esac
if [ -z "${WINDOWS_SIGN_PFX:-}" ]; then
	exit 0
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf '%s' "$WINDOWS_SIGN_PFX" | base64 -d >"$work/cert.pfx"
osslsigncode sign -pkcs12 "$work/cert.pfx" -pass "${WINDOWS_SIGN_PASSWORD:-}" \
	-n InCentru -i https://github.com/InCentru/incentru \
	-h sha256 -t http://timestamp.digicert.com \
	-in "$file" -out "$work/signed.exe"
mv "$work/signed.exe" "$file"
