#!/usr/bin/env bash
# Prepare a Pi 5 EEPROM file locally. No flash, update scheduling or OTP writes.
set -euo pipefail
umask 077
cd -- "$(dirname -- "$0")"
# shellcheck disable=SC1091
source ./settings.sh

die() { printf '%s\n' "$*" >&2; exit 1; }
grep -aq 'raspberrypi,5-model-b' /sys/firmware/devicetree/base/compatible 2>/dev/null ||
    die 'Run on the target Raspberry Pi 5 Model B using Raspberry Pi OS.'
[[ -s private/public.pem ]] || die 'Missing private/public.pem. Generate the boot signing key first.'
work=$(mktemp -d private/.eeprom.XXXXXX)
trap 'rm -rf -- "$work"' EXIT
rpi-eeprom-config > "$work/current.conf"
grep -q '=' "$work/current.conf" || die 'Could not read the running bootloader settings.'
if grep -Eq '^[[:space:]]*SIGNED_BOOT[[:space:]]*=[[:space:]]*1' "$work/current.conf"; then
    die 'This procedure is for stock boards without Secure Boot.'
fi
[[ -s private/original.conf ]] || cp "$work/current.conf" private/original.conf
firmware=$(rpi-eeprom-update -l)
[[ -s $firmware ]] || die 'No installed EEPROM firmware found. Update the rpi-eeprom package.'

# Keep unrelated settings, including those in conditional sections.
awk '!/^[[:space:]]*(BOOT_ORDER|NET_INSTALL_ENABLED|HTTP_(HOST|PATH|PORT|CACERT_HASH))[[:space:]]*=/' \
    "$work/current.conf" > "$work/boot.conf"
cat >> "$work/boot.conf" <<EOF
[all]
BOOT_ORDER=0xf71
NET_INSTALL_ENABLED=0
HTTP_HOST=$BOOT_HOST
HTTP_PATH=$BOOT_PATH
HTTP_PORT=$BOOT_PORT
EOF
extra=()
if [[ $BOOT_SCHEME == https ]]; then
    [[ -s private/ca.pem ]] || die 'Place the trusted root CA certificate for your HTTPS server in private/ca.pem.'
    openssl x509 -in private/ca.pem -outform DER -out "$work/ca.der"
    hash=$(sha256sum "$work/ca.der")
    printf 'HTTP_CACERT_HASH=%s\n' "${hash%% *}" >> "$work/boot.conf"
    extra=(--cacertder "$work/ca.der")
fi

rpi-eeprom-config -c "$work/boot.conf" -p private/public.pem "${extra[@]}" \
    -o "$work/pieeprom.bin" "$firmware"
rpi-eeprom-config "$work/pieeprom.bin" | cmp - "$work/boot.conf"
mv "$work/boot.conf" "$work/pieeprom.bin" private/

cat <<EOF
Prepared private/pieeprom.bin from $firmware. No hardware changes made.
Review private/boot.conf and verify $BOOT_BASE/{boot.sig,boot.img}.
Only on this stock Pi 5, with stable power, apply manually from this directory:
  sudo rpi-eeprom-update -d -f ./private/pieeprom.bin
  sudo reboot
Keep the SD card installed through the reboot. After the Pi starts, shut down,
remove the SD card and power on with Ethernet connected. SD boots first for rescue.
Stock EEPROM updates can remove the custom key and CA. Rebuild before upgrading.
EOF
