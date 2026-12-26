#!/usr/bin/env bash
# Check a published image with the public key only, using a local HTTP server.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
work=$(mktemp -d)
trap 'if [[ -n ${server:-} ]]; then kill "$server" 2>/dev/null || true; fi; rm -rf -- "$work"' EXIT
cp settings.sh check-server.sh "$work/"
cd "$work"
mkdir -p private site/pi5 site/screen/{1,2}
echo first >site/screen/1/index.html
echo second >site/screen/2/index.html
/usr/bin/python3 -u - >port 2>server.log <<'PY' &
from functools import partial
from http.server import HTTPServer, SimpleHTTPRequestHandler
with HTTPServer(("127.0.0.1", 0), partial(SimpleHTTPRequestHandler, directory="site")) as server:
    print(server.server_port)
    server.serve_forever()
PY
server=$!
for _ in {1..100}; do [[ -s port ]] && break; sleep 0.05; done
[[ -s port ]] || { cat server.log >&2; exit 1; }
origin="http://127.0.0.1:$(cat port)"
printf 'SIGNAGE_ORIGIN=http://127.0.0.1\nSIGNAGE_HTTP_PORT=%s\n' "$(cat port)" >.env
check() {
    env -i PATH="$PATH" HOME="$work" NO_PROXY=127.0.0.1 ./check-server.sh --remote
}
reject() {
    if check >check.log 2>&1 || ! grep -Fq "$1" check.log; then
        cat check.log >&2
        echo "Expected failure containing $1" >&2
        exit 1
    fi
}
openssl genrsa -out signing.pem 2048
openssl pkey -in signing.pem -pubout -out private/public.pem
img=site/pi5/boot.img
mkfs.fat -C "$img" 2048
digest=$(printf 'fixture' | sha256sum)
digest=${digest%% *}
name=system-${digest:0:16}.squashfs
url="$origin/pi5/$name"
sign() {
    printf '%s\n' "$@" | mcopy -o -i "$img" - ::/system.txt
    rpi-eeprom-digest -k signing.pem -i "$img" -o site/pi5/boot.sig
}
sign "$url" "$digest" 7
printf 'fixture' >"site/pi5/$name"
check
printf 'changed' >"site/pi5/$name"
reject 'OS image SHA-256'
printf 'fixture' >"site/pi5/$name"
sign "$url" "$digest" 8
reject 'OS image size'
sign "$url" "$digest" 7 unexpected
reject 'Invalid signed system.txt'
sign "$url" "${digest^^}" 7
reject 'Invalid signed system.txt'
sign "$url" "$digest" NaN
reject 'Invalid signed system.txt'
sign "$origin/wrong/$name" "$digest" 7
reject 'Signed OS URL'
echo 'unverified' >site/pi5/boot.sig
reject 'Boot signature verification failed'
echo 'PASS: signed remote boot, metadata and OS image checks.'
