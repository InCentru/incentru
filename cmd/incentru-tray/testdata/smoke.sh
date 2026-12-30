#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# smoke.sh starts the incentru app from <dir> (incentru and incentru-tray side by side) with a
# fresh state folder, opens pages from a second start and a link, saves a screenshot of each
# in <out>, and quits the app. Then it starts the app's program alone. It fails when a step does not work.
#   smoke.sh <dir> <out> <screenshot command>
set -eu
dir=$1 out=$2 shot=$3
INCENTRU_STATE_DIR=$(mktemp -d)
export INCENTRU_STATE_DIR
chmod 700 "$INCENTRU_STATE_DIR"
mkdir -p "$out"

"$dir/incentru-tray" --check
"$dir/incentru-tray" &
app=$!
sleep 20
test -s "$INCENTRU_STATE_DIR/desktop.json"
$shot "$out/home.png" || echo "no screenshot of home.png"
"$dir/incentru-tray" --page settings
sleep 6
$shot "$out/settings.png" || echo "no screenshot of settings.png"
"$dir/incentru-tray" --link incentru://start
sleep 6
$shot "$out/start.png" || echo "no screenshot of start.png"
"$dir/incentru-tray" --quit
for _ in 1 2 3 4 5 6 7 8 9 10; do
  kill -0 "$app" 2>/dev/null || break
  sleep 1
done
if kill -0 "$app" 2>/dev/null; then
  echo "the app did not quit" >&2
  cat "$INCENTRU_STATE_DIR/tray.log" >&2 || true
  exit 1
fi
cat "$INCENTRU_STATE_DIR/tray.log" 2>/dev/null || true

# Without incentru beside it, and none installed, the app says so and records nothing.
lone=$(mktemp -d)
mkdir "$lone/home"
cp "$dir/incentru-tray" "$lone/incentru-tray"
HOME=$lone/home INCENTRU_STATE_DIR=$lone/state "$lone/incentru-tray" &
app=$!
sleep 6
$shot "$out/alone.png" || echo "no screenshot of alone.png"
kill -0 "$app"
test ! -e "$lone/state"
test ! -e "$lone/home/.local/share/applications"
kill "$app"
