#!/usr/bin/env bash
# Check a published image with the public key only, using a local HTTP server.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
work=$(mktemp -d)
trap 'if [[ -n ${server:-} ]]; then kill "$server" 2>/dev/null || true; fi; rm -rf -- "$work"' EXIT
cp settings.sh check-server.sh verify-boot.sh "$work/"
cd "$work"
mkdir -p private site/{pi4,pi5} site/screen/{1,2}
echo first >site/screen/1/index.html
echo second >site/screen/2/index.html
/usr/bin/python3 -u - >port 2>server.log <<'PY' &
import sys
from http.server import HTTPServer, SimpleHTTPRequestHandler
class Handler(SimpleHTTPRequestHandler):
    def do_GET(self):
        self.directory = "site"
        print(self.headers["Host"], self.path, file=sys.stderr)
        super().do_GET()
with HTTPServer(("127.0.0.1", 0), Handler) as server:
    print(server.server_port)
    server.serve_forever()
PY
server=$!
for _ in {1..100}; do [[ -s port ]] && break; sleep 0.05; done
[[ -s port ]] || { cat server.log >&2; exit 1; }
port=$(cat port)
origin="http://127.0.0.1:$port"
printf 'SIGNAGE_ORIGIN=http://127.0.0.1\nSIGNAGE_HTTP_PORT=%s\nSIGNAGE_PI_MODEL=5\n' "$port" >.env

# Older digest tools print usage for -v but exit successfully. Simulate this
# only during verification so the fixtures still use the real signing tool.
mkdir legacy
cat >legacy/rpi-eeprom-digest <<'SH'
#!/bin/sh
echo 'Illegal option -v' >&2
exit 0
SH
chmod +x legacy/rpi-eeprom-digest
check() {
    env -i PATH="$work/legacy:$PATH" HOME="$work" NO_PROXY=127.0.0.1,localhost ./check-server.sh "$@"
}
reject() {
    if check "${2:---remote}" >check.log 2>&1 || ! grep -Fq "$1" check.log; then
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
    rpi-eeprom-digest -k signing.pem -i "$img" -o "${img%.img}.sig"
}
sign "$url" "$digest" 7
printf 'fixture' >"site/pi5/$name"
check --remote
# Changing only the trusted key must fail even though all checksums match.
mv private/public.pem private/original.pem
openssl genrsa 2048 | openssl pkey -pubout -out private/public.pem
reject 'Boot signature verification failed'
reject 'Boot signature verification failed' site/pi5
mv private/original.pem private/public.pem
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

# A Pi 4 relay supplies only the signed boot pair. Even a valid Pi 5
# signature cannot authorize an OS URL under the wrong model's path.
sed -i 's/SIGNAGE_PI_MODEL=5/SIGNAGE_PI_MODEL=4/' .env
img=site/pi4/boot.img
mkfs.fat -C "$img" 2048
sign "$url" "$digest" 7
reject 'Signed OS URL'
sign "https://127.0.0.1/pi4/$name" "$digest" 7
reject 'Use the HTTPS SIGNAGE_ORIGIN'
sign "$origin/pi4/$name" "$digest" 7
printf 'fixture' >"site/pi4/$name"
check --remote
echo 'SIGNAGE_PI4_BOOT_HOST=localhost' >>.env
check --remote
check site/pi4
for file in boot.sig boot.img; do
    [[ $(grep -Fxc "localhost:$port /pi4/$file" server.log) == 2 ]]
done
[[ $(grep -Fxc "127.0.0.1:$port /pi4/$name" server.log) == 3 ]]
[[ $(grep -Fc "localhost:$port /" server.log) == 4 ]]
echo 'PASS: Pi 4 and 5 signed boot, relay, metadata and OS image checks.'
