#!/bin/sh
# deb postinst / rpm %post: the service user, its state directory, and a start once there is
# something to enrol with (a setup key) or an identity already. A service that runs starts again.
set -e

if ! id incentru >/dev/null 2>&1; then
	useradd --system --home-dir /var/lib/incentru --shell /usr/sbin/nologin incentru
fi
install -d -m 0700 -o incentru -g incentru /var/lib/incentru
chmod 0600 /etc/incentru/incentru.env
# Any command of root's gives the service what root left in its folder.
/usr/bin/incentru version >/dev/null 2>&1 || true

# Register the incentru:// link handler with the desktop.
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q /usr/share/applications || true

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
