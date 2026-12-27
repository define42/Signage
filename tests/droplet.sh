#!/usr/bin/env bash
# Full Compose test. Use isolated volumes, test keys, a local CA and loopback ports.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
work=$(mktemp -d)
project="signage-droplet-test-$$"
compose=(docker compose --project-name "$project" -f compose.droplet.yaml -f test.yaml)
cleanup() {
    if [[ -f $work/test.yaml ]]; then
        (cd "$work" && "${compose[@]}" down --volumes --rmi local) || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
unset "${!SIGNAGE_@}"
cp -r Dockerfile .dockerignore go.mod go.sum settings.sh pack.sh verify-boot.sh generate-key.sh compose.droplet.yaml \
    deploy web image ramfs kiosk "$work/"
cd "$work"
mkdir examples
sed 's/signage.example.org/signage.test/g' deploy/droplet.env.example >.env
for model in 4 5; do
    (
        SIGNAGE_PI_MODEL=$model
        # shellcheck source=settings.sh
        source ./settings.sh
        [[ $BOOT_BASE == "https://signage.test/pi$model" ]]
        if [[ $model == 4 ]]; then
            [[ $FIRMWARE_BASE == http://signage.test/pi4 ]]
        else
            [[ $FIRMWARE_BASE == https://signage.test/pi5 ]]
        fi
    )
done
./generate-key.sh
# Throwaway key under a mode 0700 parent. Allow the unprivileged container to read it.
install -m 0444 private/signing.pem private/droplet.pem

# Let Pebble validate HTTP-01 through the Go listener using Docker DNS.
# Trust its directory certificate only in this test container.
export PEBBLE_IMAGE=ghcr.io/letsencrypt/pebble:2.10.3
(
    id=$(docker create "$PEBBLE_IMAGE")
    trap 'docker rm "$id" >/dev/null' EXIT
    docker cp "$id:/test/config/pebble-config.json" pebble.json
    docker cp "$id:/test/certs/pebble.minica.pem" pebble-ca.pem
)
sed -i 's/"httpPort": 5002/"httpPort": 8080/' pebble.json
cat >test.yaml <<'YAML'
services:
  pebble:
    image: ${PEBBLE_IMAGE}
    command: ["-config", "/test/pebble.json", "-strict"]
    environment:
      NO_PROXY: "*"
      no_proxy: "*"
      PEBBLE_VA_NOSLEEP: "1"
      PEBBLE_WFE_NONCEREJECT: "0"
      PEBBLE_AUTHZREUSE: "0"
    volumes:
      - ./pebble.json:/test/pebble.json:ro
    ports:
      - "127.0.0.1::15000"
  web:
    environment:
      SIGNAGE_ACME_CA: https://pebble:14000/dir
      NO_PROXY: "*"
      no_proxy: "*"
    volumes:
      - ./pebble-ca.pem:/etc/ssl/certs/pebble-ca.pem:ro
    ports: !override
      - "127.0.0.1::8080"
      - "127.0.0.1::8443"
    networks:
      default:
        aliases: [signage.test]
YAML
"${compose[@]}" build web
"${compose[@]}" up -d pebble
mgmt=$("${compose[@]}" port pebble 15000)
curl -fsS --noproxy '*' --cacert pebble-ca.pem --retry 10 --retry-connrefused \
    --connect-to "pebble:15000:$mgmt" https://pebble:15000/roots/0 -o root.crt

fetch() {
    curl -fsS --noproxy '*' --cacert root.crt --connect-to "signage.test:80:$http" \
        --connect-to "signage.test:443:$https" "$@"
}
start_web() {
    "${compose[@]}" up --no-build -d --force-recreate --wait --wait-timeout 90 web
    http=$("${compose[@]}" port web 8080)
    https=$("${compose[@]}" port web 8443)
    [[ $http == 127.0.0.1:* && $https == 127.0.0.1:* ]]
    # Certificate issuance is asynchronous. Wait for a trusted HTTPS response.
    for _ in {1..60}; do
        if [[ $(fetch --max-time 3 https://signage.test/healthz 2>/dev/null) == ok ]]; then return; fi
        sleep 1
    done
    "${compose[@]}" logs --tail 50
    return 1
}
fingerprint() {
    # Firmware may omit SNI. Verify the default certificate and hostname.
    openssl s_client -connect "$https" -tls1_2 -noservername -verify_hostname signage.test \
        -verify_return_error -CAfile root.crt </dev/null | openssl x509 -noout -fingerprint -sha256
}
start_web
leaf=$(fingerprint)
[[ $(fetch https://signage.test/healthz) == ok ]]
for model in 4 5; do
    protocol=https
    if [[ $model == 4 ]]; then protocol=http; fi
    for file in boot.sig boot.img; do
        url="$protocol://signage.test/pi$model/$file"
        fetch -I "$url" -o headers
        fetch "$url" -o "$file"
        tr -d '\r' <headers | grep -ix "Content-Length: $(wc -c <"$file")"
    done
    ./verify-boot.sh private/public.pem boot.img boot.sig
    mtype -i boot.img ::/system.txt >system.txt
    mapfile -t image <system.txt
    [[ ${image[0]} == "https://signage.test/pi$model/system-${image[1]:0:16}.squashfs" ]]
    hash=$(fetch "${image[0]}" | sha256sum)
    [[ ${hash%% *} == "${image[1]}" ]]
    if [[ $model == 4 ]]; then shared_os=${image[1]}; fi
    [[ ${image[1]} == "$shared_os" ]]
done
for path in /healthz /screen1 /screen2 /pi5/boot.img /pi4/other /pi4/system-0123456789abcdef.squashfs; do
    [[ $(fetch -o /dev/null -w '%{http_code} %{redirect_url}' "http://signage.test$path") == "308 https://signage.test$path" ]]
done
fetch https://signage.test/screen1 -o briefing.html
grep -Fq '<h1>CVE briefing</h1>' briefing.html
grep -Fq '/screen/briefing.css' briefing.html
grep -Fq '/screen/briefing.js' briefing.html
[[ $(<briefing.html) != *adsb.lol* ]]
fetch https://signage.test/screen2 -o screen2.html
grep -Fq 'aria-label="Flights and ships around Denmark"' screen2.html
grep -Fq 'id="map"' screen2.html
grep -Fq 'id="vessels"' screen2.html
grep -Fq 'id="aircraft"' screen2.html
grep -Fq '/screen/screen.css' screen2.html
grep -Fq '/screen/briefing.js' screen2.html
grep -Fq '/screen/screen.js' screen2.html
for asset in briefing.css screen.css briefing.js screen.js; do
    fetch "https://signage.test/screen/$asset" -o "$asset"
    [[ -s $asset ]]
done
start_web
[[ $(fingerprint) == "$leaf" ]]
echo 'PASS: HTTP-01, certificate reuse, signed Pi 4 HTTP and Pi 5 HTTPS boot, shared OS, redirects and both screens.'
