#!/usr/bin/env bash
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

# Checks every page of the app on Example Org: what fits, what can be read, what a finger and the
# Tab key reach. It starts a demo and an app of its own, in a new folder, and stops them after.
#
# Usage: scripts/look.sh <incentru binary> [page...]     CHROME names a browser to use.
set -euo pipefail
export INCENTRU; INCENTRU="$(realpath "$1")"
export INCENTRU_STATE_DIR; INCENTRU_STATE_DIR="$(mktemp -d)"
log="$(mktemp -d)"
trap 'kill $(jobs -p) 2>/dev/null || true; wait 2>/dev/null || true; rm -rf "$INCENTRU_STATE_DIR" "$log"' EXIT
cd "$(dirname "$0")/.."

"$INCENTRU" demo --directory-address 127.0.0.1:0 --api-address 127.0.0.1:0 --site-address 127.0.0.1:0 >"$log/demo" 2>&1 &
sleep 5
"$INCENTRU" client -no-browser -port 0 >"$log/client" 2>&1 &
for _ in $(seq 60); do
  link="$(grep -oE 'http://127[^ ]*' "$log/client" | head -1 || true)"
  [ -n "$link" ] && break
  sleep 1
done
[ -n "$link" ] || { cat "$log/demo" "$log/client"; exit 1; }
node scripts/look.mjs "$link" check "${@:2}"
