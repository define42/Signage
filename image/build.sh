#!/bin/bash
# Build one browser system and a separately signed boot partition per board.
set -euo pipefail
umask 022
: "${SIGNAGE_ORIGIN:?Set SIGNAGE_ORIGIN as a Docker build argument}"
# Extract without executing any target binaries or maintainer scripts.
for pkg in /debs/*.deb; do dpkg-deb -x "$pkg" /target; done
./image/rootfs.sh /target
./image/configure.sh /target /out/boot /firmware
for board in pi5 pi4; do
    boot=/firmware/$board
    dist=/out/boot
    marker=/out/boot.sha256
    if [[ $board == pi4 ]]; then
        dist=/out/boot/pi4
        marker=/out/pi4.sha256
        mkdir -p "$dist"
    fi
    ./image/initramfs.sh /target "$(cat "$boot.version")" "$boot/system.txt" "$boot/kiosk.gz"
    ./pack.sh "$boot" "$dist" --unsigned
    sha256sum "$dist/boot.img" | cut -d' ' -f1 >"$marker"
done
