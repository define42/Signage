#!/bin/sh
# App Platform builds have no Compose bind mounts. Fetch only public artifacts.
set -eu
# The runtime server runs as a different user from the download stage.
umask 022
dest=${1:?missing boot directory}
mkdir -p "$dest"
if [ "${SIGNAGE_BUILD_PI:-0}" = 1 ]; then
    echo 'Building Pi images in Docker. Ignoring SIGNAGE_RELEASE_URL and SIGNAGE_PI4_RELEASE_URL.' >&2
    exit 0
fi

# Each download runs in its own directory. The original boot root is for Pi 5.
fetch_release() (
    case "$2" in
        ''|'""'|"''") exit 0 ;;
    esac
    url=${2%/}
    case "$url" in
        https://*/release-*) ;;
        *)
            echo "$1 requires a public HTTPS directory ending in /release-<id>." >&2
            echo 'For a Docker Pi build, remove it and set SIGNAGE_BUILD_PI=1 and SIGNAGE_ORIGIN at build time.' >&2
            exit 1 ;;
    esac
    id=${url##*/release-}
    if [ "${#id}" != 16 ] || ! printf '%s' "$id" | grep -Eq '^[0-9a-f]{16}$'; then
        echo "$1 requires 16 lowercase hex digits in the release identifier" >&2
        exit 1
    fi

    mkdir -p "$3"
    cd "$3"
    system="system-$id.squashfs"
    for file in boot.sig boot.img "$system"; do
        curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
            --connect-timeout 15 --max-time 900 -o "$file" "$url/$file"
        test -s "$file"
    done
    # The Pi verifies the signature and full OS digest at boot.
    boot_hash=$(sha256sum boot.img)
    [ "${boot_hash%% *}" = "$(head -n 1 boot.sig)" ] || {
        echo "$1 boot.img does not match boot.sig" >&2
        exit 1
    }
    case "$(sha256sum "$system")" in
        "$id"*) ;;
        *) echo "$1 system image does not match the release identifier" >&2; exit 1 ;;
    esac
    chmod 0644 boot.img boot.sig "$system"
)

fetch_release SIGNAGE_RELEASE_URL "${SIGNAGE_RELEASE_URL:-}" "$dest"
fetch_release SIGNAGE_PI4_RELEASE_URL "${SIGNAGE_PI4_RELEASE_URL:-}" "$dest/pi4"
