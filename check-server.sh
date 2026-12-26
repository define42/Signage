#!/usr/bin/env bash
# Verify a published release from the same network the Pi will boot on.
set -euo pipefail
cd -- "$(dirname -- "$0")"
# shellcheck disable=SC1091
source ./settings.sh
die() { printf '%s\n' "$*" >&2; exit 1; }
[[ $# == 1 && -n $1 ]] || die "Usage: $0 --remote | release-directory"
fetch() {
    echo "Checking $1" >&2
    curl -4 -fsS --http1.1 --connect-timeout 12 --max-time 600 --max-filesize "$2" "$1"
}
if [[ $1 == --remote ]]; then
    [[ -s private/public.pem ]] || die 'Missing the trusted boot key private/public.pem.'
    work=$(mktemp -d)
    trap 'rm -rf -- "$work"' EXIT
    fetch "$FIRMWARE_BASE/boot.sig" 4096 >"$work/boot.sig"
    fetch "$FIRMWARE_BASE/boot.img" $((160 * 1024 * 1024)) >"$work/boot.img"
    ./verify-boot.sh private/public.pem "$work/boot.img" "$work/boot.sig"

    # Only open the FAT filesystem once the local key has verified its signature.
    mtype -i "$work/boot.img" ::/system.txt >"$work/system.txt"
    mapfile -t image <"$work/system.txt"
    [[ ${#image[@]} == 3 && ${image[1]} =~ ^[0-9a-f]{64}$ && ${image[2]} =~ ^[1-9][0-9]*$ ]] ||
        die 'Invalid signed system.txt. Expected the OS URL, SHA-256 and size in bytes.'
    url="$BOOT_BASE/system-${image[1]:0:16}.squashfs"
    if [[ ${image[0]} != "$url" ]]; then
        printf 'Signed OS URL: %q\nExpected URL:  %q\n' "${image[0]}" "$url" >&2
        if [[ $PI_MODEL == 4 && $BOOT_SCHEME == http && ${image[0]} == https://* ]]; then
            die 'Use the HTTPS SIGNAGE_ORIGIN on the Pi 4. The two firmware requests still use HTTP.'
        fi
        die 'Check that SIGNAGE_ORIGIN on the Pi matches the one used to build this image.'
    fi

    # Stream the OS image so temporary storage only needs to fit the boot files.
    fetch "$url" "${image[2]}" | /usr/bin/python3 -c '
import hashlib, sys
digest = hashlib.sha256()
size = 0
while chunk := sys.stdin.buffer.read(1024 * 1024):
    digest.update(chunk)
    size += len(chunk)
if size != int(sys.argv[2]):
    sys.exit("OS image size differs from the signed size.")
if digest.hexdigest() != sys.argv[1]:
    sys.exit("OS image SHA-256 differs from the signed digest.")
' "${image[1]}" "${image[2]}"
    result='The boot signature, OS image size and SHA-256 are valid.'
else
    release=$1
    base=$(basename -- "$release")
    if [[ -f private/$base.origin && $(cat "private/$base.origin") != "$BOOT_BASE" ]]; then
        die 'The configured boot URL has changed since this release was built. Rebuild before publishing.'
    fi
    images=("$release"/system-*.squashfs)
    [[ ${#images[@]} == 1 && -s ${images[0]} ]] || die 'Expected exactly one OS image.'
    ./verify-boot.sh private/public.pem "$release/boot.img" "$release/boot.sig"
    for local_file in "$release"/boot.{sig,img}; do
        fetch "$FIRMWARE_BASE/${local_file##*/}" "$(stat -c %s "$local_file")" | cmp "$local_file" -
    done
    fetch "$BOOT_BASE/${images[0]##*/}" "$(stat -c %s "${images[0]}")" | cmp "${images[0]}" -
    result='The three files match the local release.'
fi
for page in "$PAGE_1" "$PAGE_2"; do
    echo "Checking $page"
    curl -4 -fsSL --max-time 20 --proto-redir '=https,http' -o /dev/null "$page"
done
if [[ $FIRMWARE_BASE == https://* ]]; then
    # Debian 13 provides Python 3.13, which exposes the validated chain.
    /usr/bin/python3 - "$BOOT_BASE" <<'PY'
import pathlib, socket, ssl, sys
from urllib.parse import urlparse
host = urlparse(sys.argv[1]).hostname
ctx = ssl.create_default_context(cafile="/etc/ssl/certs/ca-certificates.crt")
with socket.create_connection((host, 443), timeout=12) as sock:
    with ctx.wrap_socket(sock, server_hostname=host) as tls:
        chain = tls.get_verified_chain()
if len(chain) < 2 or chain[-1] not in ctx.get_ca_certs(binary_form=True):
    sys.exit("Unable to identify a trusted root CA. Check the server chain.")
pem = ssl.DER_cert_to_PEM_cert(chain[-1])
ca = pathlib.Path("private/ca.pem")
if ca.exists() and ca.read_text() != pem:
    sys.exit("HTTPS trust root changed. Review the certificate chain and archive private/ca.pem before rechecking.")
ca.write_text(pem)
PY
    openssl x509 -in private/ca.pem -noout -subject -issuer -fingerprint -sha256
fi
echo "$result Both page URLs responded."
