#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Draws docs/images/two-sides.png: an AI session on Example Org's demo directory as the model saw
# it, beside the InCentru Client showing the same session with the real values.
#
# The session is tools/demo/session.json: the request typed into an AI tool, the model's own words
# and the tool calls it made, recorded once from a real MCP client. This script needs no model: it
# starts `incentru demo`, sends the recorded calls to `incentru mcp` in the same order, and shows
# the answers incentru gives now. Placeholders are numbered per session, so the same calls in the
# same order give the same placeholders.
#
# Needs Go, Node and Playwright with Chromium (`npm i playwright && npx playwright install
# chromium`). Run it from anywhere: sh tools/demo/record.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
work=$(mktemp -d)
pids=""
cleanup() {
  for p in $pids; do kill "$p" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT INT TERM

mkdir -m 700 "$work/state"
echo '{}' >"$work/locks.json"
export INCENTRU_STATE_DIR="$work/state" INCENTRU_LOCKS_FILE="$work/locks.json"

(cd "$repo" && go build -o "$work/incentru" ./cmd/incentru)

"$work/incentru" demo >"$work/demo.log" 2>&1 &
pids="$pids $!"
i=0
until grep -q 'Stop with Ctrl-C' "$work/demo.log"; do
  i=$((i + 1)); [ "$i" -lt 100 ] || { cat "$work/demo.log" >&2; exit 1; }
  sleep 0.2
done

# Replay the recorded calls through the MCP server and keep its answers.
node "$here/replay.cjs" "$here/session.json" >"$work/requests.jsonl"
"$work/incentru" mcp <"$work/requests.jsonl" >"$work/answers.jsonl"

# The change the directory received, as the demo prints it.
change=$(grep 'directory: changed' "$work/demo.log" | tail -n 1 | sed 's/^[0-9:]*  *//')
[ -n "$change" ] || { echo "the recorded session changed nothing in the demo directory" >&2; exit 1; }

# The reveal session the Client shows: the only one in this fresh state directory.
session=$(ls "$work/state/reveal")

"$work/incentru" client -no-browser -port 0 >"$work/client.log" 2>&1 &
pids="$pids $!"
i=0
until grep -q '^InCentru Client: ' "$work/client.log"; do
  i=$((i + 1)); [ "$i" -lt 100 ] || { cat "$work/client.log" >&2; exit 1; }
  sleep 0.2
done
link=$(sed -n 's/^InCentru Client: //p' "$work/client.log")

mkdir -p "$repo/docs/images"
node "$here/shoot.cjs" "$here/session.json" "$work/answers.jsonl" "$link" "$session" "$change" \
  "$repo/docs/images/two-sides.png"
echo "wrote docs/images/two-sides.png"
