#!/usr/bin/env bash
# Older rpi-eeprom-digest releases print usage for -v and exit successfully.
# Verify the Pi boot signature directly with OpenSSL on every supported OS.
set -euo pipefail
key=${1:?trusted RSA public key}
image=${2:?boot.img}
signature=${3:?boot.sig}

fail() { echo 'Boot signature verification failed.' >&2; exit 1; }
[[ -s $key && -s $image && -s $signature ]] || fail
mapfile -t fields <"$signature"
[[ ${#fields[@]} == 3 && ${fields[1]} =~ ^ts:\ [0-9]+$ &&
   ${fields[2]} =~ ^rsa2048:\ ([0-9a-fA-F]{512})$ ]] || fail
rsa=${BASH_REMATCH[1]}
digest=$(sha256sum <"$image")
[[ ${fields[0]} == "${digest%% *}" ]] || { echo 'boot.img does not match boot.sig.' >&2; exit 1; }

# The signature covers boot.img itself, not the text of the checksum line.
printf '%s' "$rsa" | xxd -r -p |
    openssl dgst -sha256 -verify "$key" -signature /dev/stdin "$image" || fail
