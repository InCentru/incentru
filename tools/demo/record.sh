#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Draws docs/images/client.png: the InCentru Client showing an AI session on Example Org's demo
# helpdesk and directory, with the real values; and session-review.png and
# session-review-change.png: what the AI saw in that session, field by field; and home.png and
# home-approval.png: the Client's Home after the session, and with its changes waiting for approval.
#
# Replay the example conversation's calls through a fresh demo and MCP session. The calls and
# masking settings determine the placeholder numbers used in the plan and the changes.
#
# Needs Go, Node, Playwright with Chromium (`npm i playwright && npx playwright install chromium`).
# CHROME may name a Chrome or Chromium to use instead of Playwright's own. Run it from
# anywhere: sh tools/demo/record.sh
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
# In the recorded session the person approves the plan in the chat with the model, and the replay
# has no one to approve each change in the Client, so this state directory holds no changes.
echo '{}' >"$work/state/user-locks.json"
export INCENTRU_STATE_DIR="$work/state" INCENTRU_LOCKS_FILE="$work/locks.json"

(cd "$repo" && go build -o "$work/incentru" ./cmd/incentru)

# Free ports, so that the script also runs beside a demo you have open.
start_demo() {
  : >"$work/demo.log"
  "$work/incentru" demo --directory-address 127.0.0.1:0 --api-address 127.0.0.1:0 --site-address 127.0.0.1:0 >"$work/demo.log" 2>&1 &
  demo_pid=$!
  pids="$demo_pid"
  i=0
  until grep -q 'Stop with Ctrl-C' "$work/demo.log"; do
    i=$((i + 1)); [ "$i" -lt 100 ] || { cat "$work/demo.log" >&2; exit 1; }
    sleep 0.2
  done
}
start_demo

"$work/incentru" settings masking --preset hide-people

# Replay the recorded calls through the MCP server and keep its answers.
node "$here/replay.cjs" "$here/session.json" >"$work/requests.jsonl"
"$work/incentru" mcp <"$work/requests.jsonl" >"$work/answers.jsonl"

# The session changes both systems; the demo prints what each one received.
for system in directory helpdesk; do
  [ "$(grep -c "$system: changed" "$work/demo.log")" -eq 2 ] ||
    { echo "the recorded session did not make both changes in the demo $system" >&2; cat "$work/demo.log" >&2; exit 1; }
done

# The reveal session the Client shows: the only one in this fresh state directory.
session=$(ls "$work/state/reveal")

# Restore the sample data for the approval replay. Both people need to lack a manager again.
kill "$demo_pid"
wait "$demo_pid" || true
start_demo

"$work/incentru" client -no-browser -port 0 >"$work/client.log" 2>&1 &
pids="$pids $!"
i=0
until grep -q '^InCentru Client: ' "$work/client.log"; do
  i=$((i + 1)); [ "$i" -lt 100 ] || { cat "$work/client.log" >&2; exit 1; }
  sleep 0.2
done
link=$(sed -n 's/^InCentru Client: //p' "$work/client.log")

mkdir -p "$repo/docs/images"
# For home-approval.png the session is replayed once more with every change waiting for approval.
cat >"$work/hold.sh" <<HOLD
echo '{"approve_changes":true}' >"$work/state/user-locks.json"
"$work/incentru" mcp <"$work/requests.jsonl" >"$work/answers2.jsonl"
HOLD
HOME_SHOT="$repo/docs/images/home.png" HOME_APPROVAL="$repo/docs/images/home-approval.png" HOLD="sh $work/hold.sh" \
  node "$here/shoot.cjs" "$link" "$session" "$repo/docs/images/client.png" \
  "$repo/docs/images/session-review.png" "$repo/docs/images/session-review-change.png"
echo "wrote docs/images/client.png, session-review.png, session-review-change.png, home.png and home-approval.png"
