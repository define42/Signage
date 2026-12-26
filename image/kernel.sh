#!/usr/bin/env bash
# Extract the current Raspberry Pi OS Trixie kernel without running ARM code.
set -euo pipefail
die() { printf '%s\n' "$*" >&2; exit 1; }
[[ $# == 2 && -n $1 && -n $2 ]] || die "Usage: $0 <rootfs-dir> <boot-dir>"
root=$(realpath -m -- "$1")
boot=$(realpath -m -- "$2")
[[ $root != / && $boot != / ]] || die 'Use staging directories for the kernel.'
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"

repo=https://archive.raspberrypi.com/debian
fetch() {
    curl --proto '=https' --fail --silent --show-error --location --retry 3 \
        --connect-timeout 30 -o "$2" "$repo/$1"
}
verify() {
    [[ $1 =~ ^[0-9a-f]{64}$ ]] || die "Missing or ambiguous checksum for $2"
    printf '%s  %s\n' "$1" "$2" | sha256sum --check --status || die "Checksum mismatch for $2"
}

# Pin the refreshed keyring containing CF8A1AF502A2AA2D763BAE7E82B129927FA3303E.
# The standalone 2012 key uses a self-signature rejected by Trixie's sqv.
fetch pool/main/r/raspberrypi-archive-keyring/raspberrypi-archive-keyring_2025.1+rpt1_all.deb keyring.deb
verify 2e727149d7acb8cc7f604e66d0049161039c8aa1eaf1175e54f9e69d963d60e4 keyring.deb
dpkg-deb -x keyring.deb keys
fetch dists/trixie/InRelease InRelease
sqv --keyring keys/usr/share/keyrings/raspberrypi-archive-keyring.pgp \
    --cleartext --output Release InRelease >&2
grep -qx 'Codename: trixie' Release || die 'Unexpected Raspberry Pi release.'
index=main/binary-arm64/Packages.gz
fetch "dists/trixie/$index" Packages.gz
verify "$(awk -v path="$index" '$3 == path && length($1) == 64 {print $1}' Release)" Packages.gz
gzip -dc Packages.gz > Packages

# Follow the signed meta-package dependency, so all four outputs share one ABI.
package=$(awk '
    $1 == "Package:" { selected = ($2 == "linux-image-rpi-2712") }
    selected && $1 == "Depends:" {
        for (i=2; i<=NF; i++) if ($i ~ /^linux-image-[0-9].*-rpi-2712$/) print $i
    }' Packages)
[[ $package =~ ^linux-image-[0-9][a-z0-9.+~-]*-rpi-2712$ ]] || die 'Cannot resolve the Pi 5 kernel.'
version=${package#linux-image-}
field() {
    awk -v pkg="$package" -v key="$1:" '
        $1 == "Package:" { selected = ($2 == pkg) }
        selected && $1 == key { print $2 }' Packages
}
echo "Downloading $package for arm64" >&2
fetch "$(field Filename)" kernel.deb
verify "$(field SHA256)" kernel.deb
dpkg-deb -x kernel.deb kernel
dtb=kernel/usr/lib/$package
[[ -s $dtb/broadcom/bcm2712-rpi-5-b.dtb && -s $dtb/overlays/vc4-kms-v3d-pi5.dtbo ]] ||
    die 'Pi 5 device tree or display overlay missing.'

mkdir -p "$root/usr/lib/modules" "$root/boot" "$boot/overlays"
cp -a "kernel/usr/lib/modules/$version" "$root/usr/lib/modules/"
depmod -b "$root" -m /usr/lib/modules -a "$version" >&2
[[ -s $root/usr/lib/modules/$version/modules.dep ]] || die 'No kernel module dependencies generated.'
install -m 0644 "kernel/boot/config-$version" "$root/boot/"
install -m 0644 "kernel/boot/vmlinuz-$version" "$boot/kernel_2712.img"
install -m 0644 "$dtb"/broadcom/bcm2712*.dtb "$boot/"
cp -a "$dtb/overlays/." "$boot/overlays/"
printf '%s\n' "$version"
