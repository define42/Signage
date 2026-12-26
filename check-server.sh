#!/usr/bin/env bash
# Verify a published release from the same network the Pi will boot on.
set -euo pipefail
cd -- "$(dirname -- "$0")"
# shellcheck disable=SC1091
source ./settings.sh
release=${1:?Usage: sudo ./check-server.sh release-...}
[[ $# == 1 ]] || { echo "Specify just one release directory." >&2; exit 1; }
base=$(basename -- "$release")
if [[ -f private/$base.origin && $(cat "private/$base.origin") != "$BOOT_BASE" ]]; then
    echo 'The configured boot URL has changed since this release was built. Rebuild before publishing.' >&2
    exit 1
fi
images=("$release"/system-*.squashfs)
[[ ${#images[@]} == 1 && -s ${images[0]} ]] || { echo 'Expected exactly one OS image.' >&2; exit 1; }
rpi-eeprom-digest -k private/public.pem -i "$release/boot.img" -v "$release/boot.sig"
for local_file in "$release"/boot.{sig,img} "${images[0]}"; do
    url="$BOOT_BASE/${local_file##*/}"
    echo "Checking $url"
    curl -4 -fsS --http1.1 --connect-timeout 12 --max-time 600 \
        --max-filesize "$(stat -c %s "$local_file")" "$url" | cmp "$local_file" -
done
for page in "$PAGE_1" "$PAGE_2"; do
    echo "Checking $page"
    curl -4 -fsSL --max-time 20 --proto-redir '=https,http' -o /dev/null "$page"
done
if [[ $BOOT_BASE == https://* ]]; then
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
echo 'The three files match the local release. Both page URLs responded.'
