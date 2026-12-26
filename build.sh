#!/usr/bin/env bash
# Build on an updated, freshly rebooted 64-bit Raspberry Pi OS Lite (Trixie) Pi 5.
set -euo pipefail
cd -- "$(dirname -- "$0")"
# shellcheck disable=SC1091
source ./settings.sh
die() { printf '%s\n' "$*" >&2; exit 1; }
[[ $EUID == 0 ]] || die 'Run with sudo ./build.sh'
[[ $(dpkg --print-architecture) == arm64 ]] || die 'Use a 64-bit Pi OS installation.'
grep -aq 'raspberrypi,5-model-b' /sys/firmware/devicetree/base/compatible ||
    die 'This builder targets a Raspberry Pi 5 Model B.'
for cmd in mmdebstrap mksquashfs mkfs.fat mcopy openssl xxd rpi-eeprom-digest lsinitramfs; do
    command -v "$cmd" >/dev/null || die "Install $cmd first. See README.md."
done

version=$(uname -r)
firmware=/boot/firmware
[[ $version == *2712* && -s /lib/modules/$version/modules.dep &&
   -s $firmware/kernel_2712.img && -s $firmware/bcm2712-rpi-5-b.dtb ]] ||
    die 'Use the standard Pi 5 kernel and reboot after all upgrades.'
if [[ -f /boot/vmlinuz-$version ]]; then
    cmp -s "/boot/vmlinuz-$version" "$firmware/kernel_2712.img" ||
        die 'Firmware kernel differs from running kernel. Reboot after updating Pi OS.'
fi
umask 022
work=$(mktemp -d /var/tmp/dual-kiosk.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
root=$work/root
boot=$work/boot
dist=$work/artifacts
mkdir "$boot" "$dist"
./generate-key.sh

# Construct a clean Debian userland. No copy of the builder's accounts or home.
mapfile -t packages <image/packages
mmdebstrap --variant=minbase --architectures=arm64 \
    --include="$(IFS=,; echo "${packages[*]}")" \
    --keyring=/usr/share/keyrings/debian-archive-keyring.gpg \
    trixie "$root" \
    'deb https://deb.debian.org/debian trixie main' \
    'deb https://deb.debian.org/debian trixie-updates main' \
    'deb https://deb.debian.org/debian-security trixie-security main'

mkdir -p "$root/usr/lib/modules"
cp -a "/lib/modules/$version" "$root/usr/lib/modules/"
if [[ -f /boot/config-$version ]]; then
    cp "/boot/config-$version" "$root/boot/"
fi
chroot "$root" getent group render >/dev/null || chroot "$root" groupadd -r render
chroot "$root" useradd -m -U -G video,render -s /usr/sbin/nologin kiosk
./image/configure.sh "$root" "$dist" "$boot"
cp "$boot/system.txt" "$root/kiosk-root.info"
hash=$(sed -n '2p' "$boot/system.txt")

# Use the clean chroot's hooks, never those of the SD card's host system.
install -m 0755 ramfs/hook "$root/etc/initramfs-tools/hooks/kiosk"
install -m 0755 ramfs/kiosk "$root/etc/initramfs-tools/scripts/kiosk"
printf 'MODULES=netboot\nBUSYBOX=y\nRESUME=none\nCOMPRESS=gzip\n' \
    >"$root/etc/initramfs-tools/conf.d/zz-kiosk"
unshare --mount --propagation private bash -se -- "$root" "$version" <<'MAKE_INITRAMFS'
root=$1
for d in dev proc sys; do mount --bind "/$d" "$root/$d"; done
KIOSK_ROOT_INFO=/kiosk-root.info chroot "$root" /usr/sbin/mkinitramfs -o /kiosk.gz "$2"
MAKE_INITRAMFS
mv "$root/kiosk.gz" "$boot/"
lsinitramfs "$boot/kiosk.gz" >"$work/contents"
for file in scripts/kiosk etc/kiosk-root etc/kiosk-ca.pem etc/kiosk-ntp etc/kiosk-build-time \
    bin/curl bin/kiosk-rdate bin/kiosk-sha256sum bin/ipconfig; do
    grep -Eq "^(usr/)?$file$" "$work/contents" || die "Missing $file in initramfs"
done
for module in overlay squashfs; do
    grep -Eq "/$module\.ko(\..*)?$" "$work/contents" ||
        grep -Eq "/$module\.ko$" "/lib/modules/$version/modules.builtin" ||
        die "Missing kernel module $module"
done

cp "$firmware/kernel_2712.img" "$firmware"/bcm2712*.dtb "$boot/"
cp -r "$firmware/overlays" "$boot/"
./pack.sh "$boot" "$dist" private
release="release-${hash:0:16}"
[[ ! -e $release ]] || die "Output $release already exists. Move it away first."
chmod 0755 "$dist"
mv "$dist" "$release"
printf '%s\n' "$BOOT_BASE" >"private/$release.origin"
printf 'Upload only the contents of %s/ to %s/\n' "$release" "$BOOT_BASE"
printf 'Then run sudo ./check-server.sh %s and sudo ./prepare-eeprom.sh\n' "$release"
