#!/bin/sh
# Set up the service user and state directory. Start the service with a setup key
# or an existing identity, and restart a running service on upgrade.
set -e

if ! id incentru >/dev/null 2>&1; then
	useradd --system --user-group --home-dir /var/lib/incentru --shell /usr/sbin/nologin incentru
fi
install -d -m 0700 -o incentru -g incentru /var/lib/incentru
chmod 0600 /etc/incentru/incentru.env
# Any command of root's gives the service what root left in its folder.
/usr/bin/incentru version >/dev/null 2>&1 || true

# Register the incentru:// link handler with the desktop.
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q /usr/share/applications || true

# nFPM wraps this script in Bash functions for pacman.
if [ "${FUNCNAME:-}" = post_install ]; then
	echo "incentru: the app's window needs webkit2gtk-4.1. Install it with 'sudo pacman -S webkit2gtk-4.1'."
fi

command -v systemctl >/dev/null 2>&1 || exit 0
systemctl daemon-reload || true
if grep -q '^INCENTRU_SETUP_KEY=.' /etc/incentru/incentru.env ||
	[ -f /var/lib/incentru/identity.json ]; then
	systemctl enable incentru || true
	systemctl restart incentru || true
elif systemctl is-active --quiet incentru; then
	# A server that runs on its own goes on with the new version.
	systemctl restart incentru || true
else
	echo "incentru: open InCentru from your apps, or run 'incentru'." \
		"To run it as a server on this machine, run 'sudo incentru server install'."
fi
