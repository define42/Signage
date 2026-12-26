#!/bin/sh
# App Platform builds have no Compose bind mounts. Fetch only public artifacts.
set -eu
dest=${1:?missing boot directory}
mkdir -p "$dest"
case "${SIGNAGE_RELEASE_URL:-}" in
    ''|'""'|"''") exit 0 ;;
esac
if [ "${SIGNAGE_BUILD_PI:-0}" = 1 ]; then
    echo 'Building the Pi image in Docker. Ignoring SIGNAGE_RELEASE_URL.' >&2
    exit 0
fi
url=${SIGNAGE_RELEASE_URL%/}
case "$url" in
    https://*/release-*) ;;
    *)
        echo 'SIGNAGE_RELEASE_URL requires a public HTTPS directory ending in /release-<id>.' >&2
        echo 'For a Docker Pi build, remove it and set SIGNAGE_BUILD_PI=1 and SIGNAGE_ORIGIN at build time.' >&2
        exit 1 ;;
esac
id=${url##*/release-}
if [ "${#id}" != 16 ] || ! printf '%s' "$id" | grep -Eq '^[0-9a-f]{16}$'; then
    echo 'Expected 16 lowercase hex digits in the release identifier' >&2
    exit 1
fi

cd "$dest"
system="system-$id.squashfs"
for file in boot.sig boot.img "$system"; do
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
        --connect-timeout 15 --max-time 900 -o "$file" "$url/$file"
    test -s "$file"
done
# Catch mismatched downloads here. The Pi verifies the signature and full OS digest.
boot_hash=$(sha256sum boot.img)
[ "${boot_hash%% *}" = "$(head -n 1 boot.sig)" ] || {
    echo 'boot.img does not match boot.sig' >&2
    exit 1
}
case "$(sha256sum "$system")" in
    "$id"*) ;;
    *) echo 'The system image does not match the release identifier' >&2; exit 1 ;;
esac
chmod 0644 boot.img boot.sig "$system"
