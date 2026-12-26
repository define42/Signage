#!/usr/bin/env bash
# Package the Pi boot partition without a partition table.
set -euo pipefail
boot=${1:?boot tree}
dist=${2:?empty boot output directory}
keys=${3:?signing key directory or --unsigned}
# FAT32 with 512-byte clusters. Allow 8 MiB beyond the source tree.
size=$(( $(du -sk --apparent-size "$boot" | cut -f1) + 8192 ))
(( size >= 40960 )) || size=40960
(( size <= 163840 )) || { echo 'Boot partition exceeds 160 MiB' >&2; exit 1; }
mkfs.fat -F 32 -s 1 -C "$dist/boot.img" "$size"
mcopy -i "$dist/boot.img" -s "$boot"/* ::/
chmod 0644 "$dist/boot.img"
if [[ $keys == --unsigned ]]; then exit 0; fi
chmod 0644 "$dist"/system-*.squashfs
rpi-eeprom-digest -k "$keys/signing.pem" -i "$dist/boot.img" -o "$dist/boot.sig"
"$(dirname -- "$0")/verify-boot.sh" "$keys/public.pem" "$dist/boot.img" "$dist/boot.sig"
chmod 0644 "$dist/boot.sig"
