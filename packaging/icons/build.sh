#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Regenerates the PNG, ICO and ICNS icons from incentru.svg.
# Needs rsvg-convert (librsvg2-bin), convert (imagemagick) and png2icns (icnsutils).
set -eu
cd "$(dirname "$0")"

for s in 16 24 32 48 128 256 512; do
  rsvg-convert -w "$s" -h "$s" incentru.svg -o "tmp-$s.png"
done
cp tmp-256.png incentru-256.png
cp tmp-512.png incentru-512.png

convert tmp-16.png tmp-24.png tmp-32.png tmp-48.png tmp-256.png incentru.ico

# The paused icon is the same mark, greyscale and faded, for the tray when the AI is paused.
for s in 16 24 32 48 256; do
  convert "tmp-$s.png" -colorspace Gray -channel A -evaluate multiply 0.55 +channel "paused-$s.png"
done
convert paused-16.png paused-24.png paused-32.png paused-48.png paused-256.png incentru-paused.ico

png2icns incentru.icns tmp-16.png tmp-32.png tmp-128.png tmp-256.png tmp-512.png

rm -f tmp-*.png paused-*.png

# The Windows tray embeds its two icons and carries the main one in its resources.
cp incentru.ico incentru-paused.ico ../../cmd/incentru-tray/icons/

# The app on Linux and macOS: its menu icons, and the icons of its desktop entry.
rsvg-convert -w 64 -h 64 incentru.svg -o ../../cmd/incentru-tray/icons/incentru.png
convert ../../cmd/incentru-tray/icons/incentru.png -colorspace Gray -channel A -evaluate multiply 0.55 +channel \
  ../../cmd/incentru-tray/icons/incentru-paused.png
# The macOS menu bar wants a template image: the mark's shapes in black on nothing.
sed -e '/<rect/d' -e 's/fill="#[0-9A-Fa-f]*"/fill="#000"/g' incentru.svg > tmp-template.svg
rsvg-convert -w 44 -h 44 tmp-template.svg -o ../../cmd/incentru-tray/icons/incentru-template.png
rm -f tmp-template.svg
cp incentru-256.png incentru.svg ../../cmd/incentru-tray/icons/
(cd ../../cmd/incentru-tray && go generate)

# The picture beside the first and last pages of the Windows setup.
rsvg-convert -w 112 -h 112 incentru.svg -o tmp-112.png
convert -size 164x314 xc:'#07080a' tmp-112.png -gravity center -composite -type TrueColor BMP3:../windows/sidebar.bmp
rm -f tmp-112.png
