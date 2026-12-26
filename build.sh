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
install -d -m 0700 private
if [[ ! -e private/signing.pem ]]; then
    [[ ! -e private/public.pem ]] || die 'Restore the original private/signing.pem before rebuilding.'
    (umask 077; openssl genrsa -out private/signing.pem 2048)
fi
openssl pkey -in private/signing.pem -pubout -out "$work/public.pem"
if [[ -e private/public.pem ]]; then
    cmp "$work/public.pem" private/public.pem || die 'Signing key mismatch'
else
    install -m 0600 "$work/public.pem" private/public.pem
fi

# Construct a clean Debian userland. No copy of the builder's accounts or home.
packages=(
    systemd-sysv systemd-resolved systemd-timesyncd udev dbus dbus-daemon
    kmod initramfs-tools-core klibc-utils busybox ca-certificates curl
    xserver-xorg-core xserver-xorg-input-libinput xinit xauth x11-xserver-utils
    openbox wmctrl libgl1-mesa-dri libegl-mesa0 python3 chromium chromium-sandbox
    fonts-liberation fonts-dejavu-core fonts-noto-color-emoji tzdata util-linux
)
mmdebstrap --variant=minbase --architectures=arm64 \
    --include="$(IFS=,; echo "${packages[*]}")" \
    --keyring=/usr/share/keyrings/debian-archive-keyring.gpg \
    trixie "$root" \
    'deb https://deb.debian.org/debian trixie main' \
    'deb https://deb.debian.org/debian trixie-updates main' \
    'deb https://deb.debian.org/debian-security trixie-security main'

mkdir -p "$root/usr/lib/modules" "$root/opt/kiosk" "$root/etc/systemd/network"
cp -a "/lib/modules/$version" "$root/usr/lib/modules/"
if [[ -f /boot/config-$version ]]; then
    cp "/boot/config-$version" "$root/boot/"
fi
chroot "$root" getent group render >/dev/null || chroot "$root" groupadd -r render
chroot "$root" useradd -m -U -G video,render -s /usr/sbin/nologin kiosk
install -m 0755 kiosk/{session,client,screens.py} "$root/opt/kiosk/"
install -m 0644 kiosk/openbox.xml "$root/opt/kiosk/"
install -m 0644 kiosk/kiosk.service "$root/etc/systemd/system/"
printf '%s %s\n' "$OUTPUT_1" "$PAGE_1" "$OUTPUT_2" "$PAGE_2" >"$root/etc/kiosk-screens"
cat >"$root/etc/systemd/network/10-kiosk.network" <<'NET'
[Match]
Name=eth0

[Network]
DHCP=ipv4
NET
echo pi-kiosk >"$root/etc/hostname"
printf '127.0.0.1 localhost\n127.0.1.1 pi-kiosk\n::1 localhost ip6-localhost\n' >"$root/etc/hosts"
ln -sf /run/systemd/resolve/stub-resolv.conf "$root/etc/resolv.conf"
test -f "$root/usr/share/zoneinfo/$TIMEZONE" || die "Unknown time zone $TIMEZONE"
ln -sf "/usr/share/zoneinfo/$TIMEZONE" "$root/etc/localtime"
: >"$root/etc/fstab"
: >"$root/etc/machine-id"
rm -f "$root/var/lib/systemd/random-seed"
systemctl --root="$root" enable systemd-networkd.service systemd-resolved.service \
    systemd-timesyncd.service kiosk.service
systemctl --root="$root" mask getty@tty1.service apt-daily.timer apt-daily-upgrade.timer
for file in usr/lib/xorg/Xorg usr/bin/chromium usr/bin/xinit usr/bin/dbus-run-session \
    usr/bin/xrandr usr/bin/mcookie usr/sbin/runuser usr/sbin/mkinitramfs; do
    test -x "$root/$file" || die "Missing /$file in browser system"
done

# Compress the root before adding its signed metadata to the initramfs.
mksquashfs "$root" "$work/system.squashfs" -noappend -comp zstd -b 256K -processors 2
hash=$(sha256sum "$work/system.squashfs")
hash=${hash%% *}
name="system-${hash:0:16}.squashfs"
mv "$work/system.squashfs" "$dist/$name"
printf '%s\n' "$BOOT_BASE/$name" "$hash" "$(stat -c %s "$dist/$name")" >"$root/kiosk-root.info"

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
for file in scripts/kiosk etc/kiosk-root etc/kiosk-ca.pem bin/curl bin/kiosk-sha256sum bin/ipconfig; do
    grep -Eq "^(usr/)?$file$" "$work/contents" || die "Missing $file in initramfs"
done
for module in overlay squashfs; do
    grep -Eq "/$module\.ko(\..*)?$" "$work/contents" ||
        grep -Eq "/$module\.ko$" "/lib/modules/$version/modules.builtin" ||
        die "Missing kernel module $module"
done

cp "$firmware/kernel_2712.img" "$firmware"/bcm2712*.dtb "$boot/"
cp -r "$firmware/overlays" "$boot/"
cat >"$boot/config.txt" <<'CONFIG'
[all]
arm_64bit=1
kernel=kernel_2712.img
initramfs kiosk.gz followkernel
dtoverlay=vc4-kms-v3d
max_framebuffers=2
disable_fw_kms_setup=1
disable_overscan=1
disable_splash=1
CONFIG
echo 'console=tty1 boot=kiosk net.ifnames=0 noresume rw panic=15 quiet loglevel=3 vt.global_cursor_default=0' >"$boot/cmdline.txt"
./pack.sh "$boot" "$dist" private
release="release-${hash:0:16}"
[[ ! -e $release ]] || die "Output $release already exists. Move it away first."
chmod 0755 "$dist"
mv "$dist" "$release"
printf '%s\n' "$BOOT_BASE" >"private/$release.origin"
printf 'Upload only the contents of %s/ to %s/\n' "$release" "$BOOT_BASE"
printf 'Then run sudo ./check-server.sh %s and sudo ./prepare-eeprom.sh\n' "$release"
