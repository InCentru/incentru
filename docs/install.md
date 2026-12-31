# Install

How to install the app, install incentru on a server, build it from source and check that a release is genuine.

## Download

No terminal needed. Download the file for your system, open it and follow the steps. The app
opens, and asks three questions to set itself up.

- **Windows:** download [`incentru_setup_windows_amd64.exe`](https://github.com/InCentru/incentru/releases/latest/download/incentru_setup_windows_amd64.exe)
  (or [`incentru_setup_windows_arm64.exe`](https://github.com/InCentru/incentru/releases/latest/download/incentru_setup_windows_arm64.exe)
  on an Arm PC) and run it. It installs for your user only and needs no administrator. If Windows
  shows "Windows protected your PC", choose **More info**, then **Run anyway**. InCentru adds an
  icon near the clock, with the choices Open InCentru, Pause AI access, Check for updates and
  Quit InCentru. To remove it, use **Apps & features** (Installed apps) and uninstall InCentru;
  your data in `%APPDATA%\incentru` stays.
- **macOS:** download [`incentru_macos.dmg`](https://github.com/InCentru/incentru/releases/latest/download/incentru_macos.dmg),
  open it and drag **InCentru** to **Applications**, then open InCentru from there. If macOS says
  it can't check InCentru for malicious software, open **System Settings**, **Privacy &
  Security**, and choose **Open Anyway** next to InCentru.
- **Linux:** download [`incentru_linux_amd64.AppImage`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.AppImage)
  (or [`incentru_linux_arm64.AppImage`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_arm64.AppImage)
  on an Arm computer). In the file's properties, allow it to run as a program, then open it. That installs
  InCentru: you find it among your apps, and you can delete the file you downloaded. It works on
  any distribution, needs no administrator and keeps itself up to date. If you prefer a package, see [Linux packages](#the-app).

### The app

The app is the program `incentru-tray`. It has its own window, a menu bar or tray icon, notifications
with an **Approve** button, and it opens `incentru://` links. Each system installs it in its own way.
The files named `incentru-tray_…` on the releases page are this program alone, for updates and the
install script. Opened without `incentru` beside it, it opens the installed InCentru, or says that
the rest is missing and where to get it.

- **Windows:** the setup installs it. While the setup is unsigned, SmartScreen may stop it: choose
  **More info**, then **Run anyway**. Uninstalling removes the app, its `incentru://` link, its
  start-at-sign-in entry and its window state; your connections and settings in
  `%APPDATA%\incentru` stay.
- **macOS:** `InCentru.app` in the dmg opens the app. While it is unsigned, right-click it and
  choose **Open**, or choose **Open Anyway** in **System Settings**, **Privacy & Security**. The dmg
  has a text file saying so.
- **Linux packages:** [`incentru_linux_amd64.deb`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.deb)
  and [`incentru_linux_amd64.rpm`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.rpm)
  open in your software centre. On Arch Linux, download
  [`incentru_linux_amd64.pkg.tar.zst`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.pkg.tar.zst)
  and use the pacman command below. Choose `arm64` for Arm computers. All three packages put
  `incentru-tray` in `/usr/bin`, with an apps-menu entry that handles `incentru://` links.
  The app window needs GTK 3 and WebKitGTK 4.1 (`libwebkit2gtk-4.1-0` on Debian and Ubuntu,
  `webkit2gtk4.1` on Fedora, `webkit2gtk-4.1` on Arch Linux). Servers need neither.
  Without WebKitGTK, `incentru app` opens the app in your browser instead. GNOME
  shows the tray icon only with the AppIndicator extension; the window and notifications work
  without it.
- **Linux AppImage:** when you open it, it copies `incentru` and
  `incentru-tray` to `~/.local/bin` when they are missing or older, and opens the app. A newer
  installed copy stays. Those copies update themselves.
- **Install script:** on a Linux desktop session (not as root, without a setup key) `install.sh`
  also installs the app beside `incentru`, after checking it against the release's signed
  `desktop-manifest.json`, and starts it. On a Mac (not over SSH, not as root, without a setup
  key) it installs `InCentru.app` from the dmg into `/Applications`, or `~/Applications`, and links
  `incentru` to the copy inside it. The dmg is checked against `checksums.txt` only, so where the
  script can check the release's signature (OpenSSL 3), or `INCENTRU_REQUIRE_SIGNATURE` is set, it
  installs the signed plain binary instead and leaves the dmg to you. Servers get only `incentru`; to run it there as a service, see [Servers and Cloud](servers.md).

When you choose **Update** in Settings or type `incentru update`, it updates itself to the same
version, checked against the release's signed desktop manifest, and restarts. When it is older than
the `incentru` it runs, **Updates** in Settings offers to bring it along. An app installed by
a Linux package, or a developer-signed macOS app, is updated by the package or as a whole
instead.

Opened from the apps, InCentru starts in the background every time you sign in, unless you turn
that off in Settings ([The incentru app](client.md#starting-at-sign-in)). Every download is
listed in the release's signed `checksums.txt` ([Verifying a release](#verifying-a-release)).

## With a terminal

This is also how you install incentru on a server (see [Servers](servers.md)); on your own computer
the app above is enough.

`incentru` is one static binary for Linux, macOS and Windows, on amd64 and arm64. Every release
file is on the [releases page](https://github.com/InCentru/incentru/releases) and is listed in its
signed `checksums.txt` ([Verifying a release](#verifying-a-release)).

```sh
# Linux and macOS: the install script checks the binary against the release's signed manifest
# (with OpenSSL 3 or newer; otherwise against checksums.txt only), then puts it in
# /usr/local/bin when that is writable, otherwise in ~/.local/bin (INCENTRU_INSTALL_DIR chooses)
curl -fsSL https://get.incentru.com | sh

# Homebrew, on macOS and Linux
brew install incentru/tap/incentru

# Linux packages include the systemd service and an InCentru entry in the apps menu.
# Download the package from the release page and run the command for your distribution.
sudo apt install ./incentru_linux_amd64.deb       # Debian and Ubuntu
sudo dnf install ./incentru_linux_amd64.rpm       # Fedora and RHEL
sudo pacman -U ./incentru_linux_amd64.pkg.tar.zst # Arch Linux

# the container image (to run it as a server, see home-server.md)
docker run --rm ghcr.io/incentru/incentru version

# from source, with Go
go install github.com/InCentru/incentru/cmd/incentru@latest
```

On Windows, the setup above also puts `incentru` on your `PATH`. Without it, download
`incentru_windows_amd64.exe` (or `_arm64.exe`) from the releases page, rename it to `incentru.exe`
and put it in a folder on your `PATH`. Archives
(`incentru_<version>_<os>_<arch>.tar.gz`, `.zip` for Windows) hold the binary with the licence,
the notice and the README.

The bare macOS binaries are not notarized. The install script and Homebrew run the binary as it
is; a binary downloaded with a browser first needs `xattr -d com.apple.quarantine ./incentru_darwin_arm64`.

## Building

```sh
CGO_ENABLED=0 go build ./cmd/incentru
```

## Verifying a release

`checksums.txt` lists every file's SHA-256 and is signed keyless by the release workflow. Check it with cosign 3 or later (older versions cannot read the `.sigstore.json` bundle):

```sh
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/InCentru/incentru/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
sha256sum --ignore-missing -c checksums.txt
cosign verify ghcr.io/incentru/incentru:<version> \
  --certificate-identity-regexp '^https://github.com/InCentru/incentru/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The [code signing policy](code-signing.md) says which Windows files are signed and by whom, and
[Privacy](privacy.md) says what incentru connects to once it is installed.
