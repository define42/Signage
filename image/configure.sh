#!/bin/bash
set -euo pipefail
root=${1:?missing ARM64 root}
dist=${2:?missing output directory}
firmware=${3:?missing firmware directory}
# shellcheck source=settings.sh
source ./settings.sh
die() { printf '%s\n' "$*" >&2; exit 1; }
mkdir -p "$root/opt/kiosk" "$root/etc/systemd/network"
install -m 0755 kiosk/{session,client,screens.py} "$root/opt/kiosk/"
install -m 0644 kiosk/openbox.xml "$root/opt/kiosk/"
install -m 0644 kiosk/kiosk.service "$root/etc/systemd/system/"
printf '%s %s\n' "$OUTPUT_1" "$PAGE_1" "$OUTPUT_2" "$PAGE_2" >"$root/etc/kiosk-screens"
printf '%s\n' "$NTP_SERVER" >"$root/etc/kiosk-ntp"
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
    usr/bin/xrandr usr/bin/mcookie usr/sbin/runuser usr/sbin/mkinitramfs usr/sbin/rdate; do
    test -x "$root/$file" || die "Missing /$file in browser system"
done

# Compress the root before adding its signed metadata to the initramfs.
mksquashfs "$root" "$dist/system.squashfs" -noappend -comp zstd -b 256K -processors 4 -no-progress -Xcompression-level 8
hash=$(sha256sum "$dist/system.squashfs")
hash=${hash%% *}
name="system-${hash:0:16}.squashfs"
mv "$dist/system.squashfs" "$dist/$name"
chmod 0644 "$dist/$name"
size=$(stat -c %s "$dist/$name")

# Docker stages both boards. A native build stages just the running board.
for board in pi4 pi5; do
    boot="$firmware/$board"
    [[ -d $boot ]] || continue
    kernel=kernel_2712.img
    if [[ $board == pi4 ]]; then kernel=kernel8.img; fi
    printf '%s\n' "$origin/$board/$name" "$hash" "$size" >"$boot/system.txt"
    sed "s/^kernel=.*/kernel=$kernel/" image/config.txt >"$boot/config.txt"
    install -m 0644 image/cmdline.txt "$boot/"
done
