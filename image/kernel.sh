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

field() {
    awk -v pkg="$1" -v key="$2:" '
        $1 == "Package:" { selected = ($2 == pkg) }
        selected && $1 == key { print $2 }' Packages
}
extract_package() {
    local package=$1 dest=$2
    echo "Downloading $package" >&2
    fetch "$(field "$package" Filename)" package.deb
    verify "$(field "$package" SHA256)" package.deb
    dpkg-deb -x package.deb "$dest"
}

# Follow each signed meta-package so the kernel, modules, DTBs and overlays
# match. Both sets of modules go in the one OS, indexed by kernel release.
install_kernel() {
    local model=$1 flavor=$2 soc=$3 kernel=$4
    local package version dtb out="$boot/pi$model"
    package=$(awk -v meta="linux-image-rpi-$flavor" -v suffix="-rpi-$flavor$" '
        $1 == "Package:" { selected = ($2 == meta) }
        selected && $1 == "Depends:" {
            for (i=2; i<=NF; i++) if ($i ~ /^linux-image-[0-9]/ && $i ~ suffix) print $i
        }' Packages)
    [[ $package =~ ^linux-image-[0-9][a-z0-9.+~-]*-rpi-$flavor$ ]] || die "Cannot resolve the Pi $model kernel."
    version=${package#linux-image-}
    extract_package "$package" "kernel$model"
    dtb="kernel$model/usr/lib/$package"
    [[ -s $dtb/broadcom/$soc-rpi-$model-b.dtb && -s $dtb/overlays/vc4-kms-v3d-pi$model.dtbo &&
       -s $dtb/overlays/overlay_map.dtb ]] || die "Pi $model device tree or display overlay missing."

    mkdir -p "$root/usr/lib/modules" "$root/boot" "$out/overlays"
    cp -a "kernel$model/usr/lib/modules/$version" "$root/usr/lib/modules/"
    depmod -b "$root" -m /usr/lib/modules -a "$version" >&2
    [[ -s $root/usr/lib/modules/$version/modules.dep ]] || die 'No kernel module dependencies generated.'
    install -m 0644 "kernel$model/boot/config-$version" "$root/boot/"
    install -m 0644 "kernel$model/boot/vmlinuz-$version" "$out/$kernel"
    install -m 0644 "$dtb/broadcom/$soc"*.dtb "$out/"
    cp -a "$dtb/overlays/." "$out/overlays/"
    printf '%s\n' "$version" >"$boot/pi$model.version"
}

install_kernel 5 2712 bcm2712 kernel_2712.img
install_kernel 4 v8 bcm2711 kernel8.img

# The Pi 4 boots VideoCore firmware from the FAT image. Pi 5 has it in EEPROM.
extract_package raspi-firmware firmware
install -m 0644 firmware/usr/lib/raspi-firmware/{start4.elf,fixup4.dat,LICENCE.broadcom} "$boot/pi4/"
