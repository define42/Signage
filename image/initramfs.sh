#!/usr/bin/env bash
# Assemble Debian Trixie's initramfs without running target programs.
set -euo pipefail
export LC_ALL=C
umask 022
die() { printf '%s\n' "$*" >&2; exit 1; }
[[ $# == 4 ]] || die "Usage: $0 <arm64-root> <kernel-version> <root-info> <output.gz>"
root=$(realpath -e -- "$1")
version=$2
info=$3
output=$4
repo=$(cd -- "$(dirname -- "$0")/.." && pwd)
[[ $version =~ ^[0-9][a-zA-Z0-9._+~-]*$ ]] || die 'Invalid kernel version'
modules=usr/lib/modules/$version
[[ -s $root/$modules/modules.dep.bin ]] || die "Run depmod for $version in the target first"
[[ -s $root/etc/ssl/certs/ca-certificates.crt ]] || die 'Missing target CA bundle'
mapfile -t image <"$info"
[[ ${#image[@]} == 3 && ${image[0]} =~ ^https?://[^[:space:]]+$ &&
   ${image[1]} =~ ^[0-9a-f]{64}$ && ${image[2]} =~ ^[1-9][0-9]*$ ]] ||
    die 'Expected a root image URL, SHA-256 and length in bytes'

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
tree=$work/initrd
mkdir -p "$tree"/{etc,run,conf,usr/{bin,sbin,lib/systemd},scripts/{init-top,init-bottom}}
for dir in bin sbin lib; do ln -s "usr/$dir" "$tree/$dir"; done

# Copy the transitive ELF dependencies without using ldd on foreign programs.
# Debian's systemd binaries also use the private systemd library directory.
lib=usr/lib/aarch64-linux-gnu
copy_elf() {
    local src=$1 dest=${2:-$1} headers soname dep
    [[ ! -e $tree/$dest ]] || return 0
    headers=$(readelf -W -h -d "$root/$src")
    [[ $headers =~ Machine:[[:space:]]+AArch64 ]] || die "Expected ARM64 ELF: $src"
    install -Dm0755 "$root/$src" "$tree/$dest"
    while IFS= read -r soname; do
        dep=$lib/$soname
        [[ -f $root/$dep ]] || dep=$lib/systemd/$soname
        [[ -f $root/$dep ]] || die "Missing $soname required by $src"
        copy_elf "$dep"
    done < <(sed -n 's/^.*(NEEDED).*\[\([^]]*\)\].*$/\1/p' <<<"$headers")
}
copy_elf "$lib/ld-linux-aarch64.so.1"
ln -s aarch64-linux-gnu/ld-linux-aarch64.so.1 "$tree/usr/lib/ld-linux-aarch64.so.1"
for bin in busybox curl kmod udevadm; do copy_elf "usr/bin/$bin"; done
copy_elf usr/bin/sha256sum usr/bin/kiosk-sha256sum
copy_elf usr/sbin/rdate usr/bin/kiosk-rdate
copy_elf usr/lib/klibc/bin/ipconfig usr/bin/ipconfig
install -m0755 "$root"/usr/lib/klibc-*.so "$tree/usr/lib/"
for applet in sh cat mkdir ln mount umount rm nuke date sleep clear chvt reboot halt run-init; do
    ln -s busybox "$tree/usr/bin/$applet"
done
ln -s ../bin/kmod "$tree/usr/sbin/modprobe"

# Retain the stock initramfs-tools startup, DHCP and switch-root logic.
tools=$root/usr/share/initramfs-tools
install -m0755 "$tools/init" "$tree/init"
install -m0755 "$tools"/scripts/{functions,local,nfs} "$repo/ramfs/kiosk" "$tree/scripts/"
echo DPKG_ARCH=arm64 >"$tree/conf/arch.conf"
echo RESUME=none >"$tree/conf/initramfs.conf"
printf '%s\n' "${image[@]}" >"$tree/etc/kiosk-root"
date +%s >"$tree/etc/kiosk-build-time"
install -m0644 "$root/etc/kiosk-ntp" "$tree/etc/kiosk-ntp"
install -m0644 "$root/etc/ssl/certs/ca-certificates.crt" "$tree/etc/kiosk-ca.pem"

# udev loads drivers by modalias and moves /dev onto the final root. Trixie
# opens libkmod and its compression backends dynamically. The Pi kernel can
# ship XZ modules without enabling CONFIG_MODULE_DECOMPRESS.
for so in libkmod.so.2 liblzma.so.5 libzstd.so.1; do copy_elf "$lib/$so"; done
ln -s ../../bin/udevadm "$tree/usr/lib/systemd/systemd-udevd"
rule=usr/lib/udev/rules.d/80-drivers.rules
install -Dm0644 "$root/$rule" "$tree/$rule"
for stage in init-top init-bottom; do
    install -m0755 "$tools/scripts/$stage/udev" "$tree/scripts/$stage/udev"
    echo "/scripts/$stage/udev" >"$tree/scripts/$stage/ORDER"
done

# Resolve against this kernel only. Include dependencies for any Ethernet
# drivers shipped as modules instead of being compiled into the kernel.
mkdir -p "$tree/$modules" "$work/index"
ln -s "$root/usr/lib" "$work/index/lib"
ln -s "$root/usr" "$work/index/usr"
cp "$root/$modules"/modules.{builtin,builtin.modinfo,order} "$tree/$modules/"
case "$version" in
    *-rpi-v8) ethernet=(genet mdio_bcm_unimac bcm7xxx) ;;
    *-rpi-2712) ethernet=(macb) ;;
    *) die "Unsupported Raspberry Pi kernel $version" ;;
esac
for driver in "${ethernet[@]}" broadcom af_packet loop squashfs overlay; do
    modprobe -C /dev/null -d "$work/index" -S "$version" --show-depends "$driver" >"$work/deps"
    while read -r action path; do
        [[ $action == insmod ]] || continue
        install -Dm0644 "$path" "$tree/$modules/${path#*/lib/modules/"$version"/}"
    done <"$work/deps"
done
depmod -b "$tree" -m /usr/lib/modules "$version"
(
    cd "$tree"
    find . -print0 | sort -z | cpio --quiet --null -o -H newc --owner=0:0
) | gzip -n >"$work/initramfs.gz"
mv -- "$work/initramfs.gz" "$output"
