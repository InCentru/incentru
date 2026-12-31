#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# service_macos.sh installs the service of <dir>/incentru on this Mac and checks that commands typed
# with sudo are about the service's systems and other commands about the user's own, and that
# installing again leaves files outside the service's folder alone, whatever links the service's
# user put there. It removes the service and its folder at the end: don't run it on a Mac whose
# service you use.
#   service_macos.sh <dir>
set -eu
source_binary=$1/incentru
state="/Library/Application Support/incentru"
log=/Library/Logs/incentru/server.log
if [ -e "$state" ]; then
	echo "there is a service on this Mac already: $state" >&2
	exit 1
fi
work=$(mktemp -d)
bin=$(sudo mktemp -d /private/tmp/incentru.XXXXXXXX)
sudo chmod 755 "$bin"
incentru=$bin/incentru
secret=$work/secret
finish() {
	sudo "$incentru" server uninstall --purge || true
	sudo rm -rf "$work" "$bin"
}
trap finish EXIT
sudo install -m 755 "$source_binary" "$incentru"
fail() {
	echo "FAILED: $*" >&2
	exit 1
}
step() { echo "--- $*"; }
own() { HOME=$work/home "$incentru" "$@"; }
# What there is to see of the file outside the folder.
seen() { sudo stat -f '%Su %Sg %Lp %z %m' "$secret" && sudo cat "$secret"; }
unchanged() { [ "$(seen)" = "$before" ] || fail "$1 changed the file outside: $(seen)"; }

step "install the service"
mkdir "$work/home"
sudo "$incentru" server install --name office-mac
tries=0
until launchctl print system/com.incentru.server | grep -q 'state = running'; do
	tries=$((tries + 1))
	[ $tries -lt 30 ] || fail "the service does not run"
	sleep 1
done

step "each list shows its own systems"
own connection add website --name mine --set addresses=example.org
sudo "$incentru" connection add website --name shop --set addresses=example.org
sudo "$incentru" connection list >"$work/service.txt"
own connection list >"$work/own.txt" 2>"$work/own.err"
cat "$work/service.txt" "$work/own.txt" "$work/own.err"
grep -q shop "$work/service.txt" || fail "sudo does not show the service's system"
! grep -q mine "$work/service.txt" || fail "sudo shows the user's own system"
grep -q mine "$work/own.txt" || fail "the user's own system is missing"
! grep -q shop "$work/own.txt" || fail "the user sees the service's system"
grep -q 'This is your own incentru' "$work/own.err" || fail "nothing says that this is the user's own incentru"
[ "$(stat -f %Su "$state/local.json")" = "$(id -un)" ] || fail "the service's user does not own what sudo wrote"

step "the log"
sudo "$incentru" server logs

step "install again over links and a second name"
echo a-secret-of-roots | sudo tee "$secret" >/dev/null
sudo chmod 600 "$secret"
sudo chown root:wheel "$secret"
before=$(seen)
ln -s "$secret" "$state/link"
rm -f "$log"
ln -s "$secret" "$log"
if ln "$secret" "$state/second"; then
	echo "a user can give a second name to a file of root's here"
else
	echo "a user can't give a second name to a file of root's here: root does it"
	sudo ln "$secret" "$state/second"
fi
! sudo "$incentru" server logs 2>&1 | grep -q a-secret || fail "the log shows a file only root can read"
sudo "$incentru" server install 2>"$work/again.err" || { cat "$work/again.err"; fail "installing again"; }
cat "$work/again.err"
grep -q "$state/second" "$work/again.err" || fail "nothing says that the file with a second name was left"
unchanged "installing again"
sudo "$incentru" connection list | grep -q shop || fail "installing again lost the service's system"

step "settings that are a link"
rm "$state/incentru.env"
ln -s "$secret" "$state/incentru.env"
if sudo "$incentru" server install 2>"$work/refused.err"; then
	fail "installed over settings that are a link"
fi
cat "$work/refused.err"
grep -q "$state/incentru.env" "$work/refused.err" || fail "the message does not name the file"
! grep -q a-secret "$work/refused.err" || fail "the message shows the file only root can read"
unchanged "the refused install"
echo "all good"
