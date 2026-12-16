# Icons

The InCentru mark in the formats the desktop apps need.

- `incentru.svg`: the source. Everything else is generated from it.
- `incentru.ico`, `incentru-paused.ico`: Windows icons (16 to 256 px). The paused one is greyscale and faded.
- `incentru.icns`: the macOS icon.
- `incentru-256.png`, `incentru-512.png`: PNGs for Linux packages and other uses.

To regenerate them after changing the SVG, run `./build.sh`. It needs `rsvg-convert`
(`librsvg2-bin`), `convert` (`imagemagick`) and `png2icns` (`icnsutils`).

`build.sh` also copies the icons the app needs into `cmd/incentru-tray/icons/` and regenerates the
tray's Windows resources (`go generate`).
- `packaging/windows/sidebar.bmp` (the Windows setup's side picture, 164x314) is made from `incentru.svg` too: see `build.sh`.
