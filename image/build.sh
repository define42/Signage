#!/bin/bash
# Finish the unsigned Docker artifacts. The server signs this image once at startup.
set -euo pipefail
umask 022
: "${SIGNAGE_ORIGIN:?Set SIGNAGE_ORIGIN as a Docker build argument}"
# Extract without executing any target binaries or maintainer scripts.
for pkg in /debs/*.deb; do dpkg-deb -x "$pkg" /target; done
./image/rootfs.sh /target
./image/configure.sh /target /out/boot /firmware
./image/initramfs.sh /target "$(cat /kernel-version)" /firmware/system.txt /firmware/kiosk.gz
./pack.sh /firmware /out/boot --unsigned
sha256sum /out/boot/boot.img | cut -d' ' -f1 >/out/boot.sha256
