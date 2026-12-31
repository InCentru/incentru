#!/bin/sh
# Stop the service and delete root's cached release on removal. Keep both on upgrade.
set -e
# pacman calls nFPM's pre_remove function with the version, only on removal.
# dpkg passes remove and rpm passes 0 on the last uninstall.
case "${FUNCNAME:-}:${1:-}" in
pre_remove:* | *:remove | *:0)
	if command -v systemctl >/dev/null 2>&1; then
		systemctl disable --now incentru || true
	fi
	rm -rf /var/cache/incentru
	;;
esac
