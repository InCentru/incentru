# Install

How to install incentru, build it from source and check that a release is genuine.

## Download

No terminal needed. Download the file for your system, open it and follow the steps. InCentru
starts and opens in your browser.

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
- **Linux:** download [`incentru_linux_amd64.deb`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.deb)
  or [`incentru_linux_amd64.rpm`](https://github.com/InCentru/incentru/releases/latest/download/incentru_linux_amd64.rpm)
  (`arm64` for Arm computers), open it in your software centre and install it. Then find
  **InCentru** among your apps.

Opened from the apps, InCentru starts in the background every time you sign in, unless you turn
that off in Settings ([The InCentru Client](client.md#starting-at-sign-in)). Every download is
listed in the release's signed `checksums.txt` ([Verifying a release](#verifying-a-release)).

## With a terminal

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

# Debian, Ubuntu, Fedora, RHEL: the deb or rpm package from the releases page, which also installs
# the systemd service (not started; see cloud.md) and an InCentru entry in the apps menu
sudo apt install ./incentru_linux_amd64.deb     # or: sudo dnf install ./…rpm

# the container image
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
