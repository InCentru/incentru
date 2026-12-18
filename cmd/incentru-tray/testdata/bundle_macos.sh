#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# bundle_macos.sh builds InCentru.app and its disk image from <dir> (incentru and incentru-tray
# side by side), opens the app as Finder does, opens it again while it runs, opens an incentru://
# link, saves a screenshot after each step in <out>, and checks that an ad hoc signed bundle can
# be signed again once its app build is replaced, as the app's self-update does. It fails when a
# step does not work. It uses the user's own state folder and installs the app in ~/Applications.
#   bundle_macos.sh <dir> <out>
set -eux
dir=$1 out=$2
# A step that hangs (a system dialog, say) leaves a screenshot and the app's log.
(
	sleep 300
	echo "bundle_macos.sh timed out" >&2
	screencapture -x "$out/bundle-timeout.png" || true
	cat "$HOME/Library/Application Support/incentru/tray.log" >&2 2>/dev/null || true
	kill -TERM $$
) &
watchdog=$!
root=$(cd "$(dirname "$0")/../../.." && pwd)
work=$(mktemp -d)
mkdir -p "$out"
state="$HOME/Library/Application Support/incentru"
lsregister=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister

"$root/packaging/macos/build-app.sh" 0.0.0-ci "$dir/incentru" "$work" "$dir/incentru-tray" >/dev/null
"$root/packaging/macos/build-dmg.sh" "$work" "$work/incentru_macos.dmg" >/dev/null
# Installed as from the disk image: LaunchServices takes no link handlers from temporary folders.
mkdir -p "$HOME/Applications"
rm -rf "$HOME/Applications/InCentru.app"
ditto "$work/InCentru.app" "$HOME/Applications/InCentru.app"
app=$HOME/Applications/InCentru.app
codesign --verify --strict "$app"
codesign -dv "$app" 2>&1 | grep -q Signature=adhoc
hdiutil imageinfo "$work/incentru_macos.dmg" >/dev/null
"$lsregister" -f "$app"
sleep 2

running() { pgrep -x incentru-tray | wc -l | tr -d ' '; }
fail() {
	echo "$1" >&2
	cat "$state/tray.log" >&2 2>/dev/null || true
	exit 1
}

open "$app"
sleep 20
test -s "$state/desktop.json" || fail "the app did not start"
[ "$(running)" = 1 ] || fail "$(running) copies of the app run"
screencapture -x "$out/bundle-home.png" || true

# Closing the window and opening the app again shows the window; no second app starts.
osascript -e 'tell application "System Events" to keystroke "w" using command down' || true
sleep 2
open "$app"
sleep 6
[ "$(running)" = 1 ] || fail "opening the app again started another one"
screencapture -x "$out/bundle-reopen.png" || true

open 'incentru://settings'
sleep 6
[ "$(running)" = 1 ] || fail "the link started another app"
screencapture -x "$out/bundle-link.png" || true

"$app/Contents/MacOS/incentru-tray" --quit
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(running)" = 0 ] && break
	sleep 1
done
[ "$(running)" = 0 ] || fail "the app did not quit"
cat "$state/tray.log" 2>/dev/null || true

# What the self-update does in an ad hoc signed bundle: a single-architecture build in place of
# the universal one, then the bundle signed again.
arch=$(uname -m)
lipo -thin "$arch" -output "$work/thin" "$app/Contents/MacOS/incentru-tray" 2>/dev/null || cp "$app/Contents/MacOS/incentru-tray" "$work/thin"
cp "$work/thin" "$app/Contents/MacOS/incentru-tray"
codesign --force -s - "$app"
codesign --verify --strict "$app"
kill "$watchdog" 2>/dev/null || true
echo "the bundle and its disk image work"
