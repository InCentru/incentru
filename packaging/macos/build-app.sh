#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds InCentru.app around the incentru program. Opened from Finder, the program sees that it
# runs inside an app and opens the Client, starting it at every sign-in.
#   build-app.sh <version> <incentru binary for macOS, universal or one arch> <folder to write InCentru.app in>
set -eu

if [ $# -ne 3 ]; then
	echo "usage: $0 <version> <incentru binary> <out folder>" >&2
	exit 2
fi
version=${1#v}
binary=$2
out=$3
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
short=$(printf '%s' "$version" | sed 's/[^0-9.].*//')
[ -n "$short" ] || short=0.0.0

app=$out/InCentru.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$binary" "$app/Contents/MacOS/incentru"
chmod 755 "$app/Contents/MacOS/incentru"
cp "$root/packaging/icons/incentru.icns" "$app/Contents/Resources/incentru.icns"
cp "$root/LICENSE" "$root/NOTICE" "$app/Contents/Resources/"
cat >"$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>com.incentru.app</string>
	<key>CFBundleName</key>
	<string>InCentru</string>
	<key>CFBundleDisplayName</key>
	<string>InCentru</string>
	<key>CFBundleExecutable</key>
	<string>incentru</string>
	<key>CFBundleIconFile</key>
	<string>incentru</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>$short</string>
	<key>CFBundleVersion</key>
	<string>$version</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>LSMinimumSystemVersion</key>
	<string>11.0</string>
	<key>LSUIElement</key>
	<true/>
	<key>NSHumanReadableCopyright</key>
	<string>Licensed under the Apache License 2.0</string>
</dict>
</plist>
PLIST
echo "$app"
