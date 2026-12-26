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
cp -r Dockerfile .dockerignore go.mod settings.sh pack.sh generate-key.sh compose.droplet.yaml \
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

# Validate production ACME settings without issuing any certificate. Use
# Caddy's private test CA for the network test, retaining the actual routes.
docker run --rm --network none --env-file .env \
    -v "$PWD/deploy/Caddyfile:/etc/caddy/Caddyfile:ro" caddy:2-alpine \
    caddy validate --config /etc/caddy/Caddyfile
sed '/^\stls {$/,/^\s}$/c\    tls internal' deploy/Caddyfile >test.Caddyfile
grep -qx '    tls internal' test.Caddyfile
cat >test.yaml <<'YAML'
services:
  gateway:
    ports: !override
      - "127.0.0.1::80"
      - "127.0.0.1::443"
    volumes:
      - ./test.Caddyfile:/etc/caddy/Caddyfile:ro
YAML
"${compose[@]}" build web
"${compose[@]}" up --no-build -d --wait --wait-timeout 90
http=$("${compose[@]}" port gateway 80)
https=$("${compose[@]}" port gateway 443)
[[ $http == 127.0.0.1:* && $https == 127.0.0.1:* ]]
[[ $(docker inspect -f '{{len .HostConfig.PortBindings}}' "$("${compose[@]}" ps -q web)") == 0 ]]
for _ in {1..30}; do
    if "${compose[@]}" exec -T gateway test -s /data/caddy/pki/authorities/local/root.crt; then break; fi
    sleep 1
done
"${compose[@]}" cp gateway:/data/caddy/pki/authorities/local/root.crt ./root.crt
fetch() {
    curl -fsS --noproxy '*' --cacert root.crt --connect-to "signage.test:80:$http" \
        --connect-to "signage.test:443:$https" "$@"
}
[[ $(fetch https://signage.test/healthz) == ok ]]
for model in 4 5; do
    protocol=https
    if [[ $model == 4 ]]; then protocol=http; fi
    for file in boot.sig boot.img; do
        fetch "$protocol://signage.test/pi$model/$file" -o "$file"
    done
    rpi-eeprom-digest -k private/public.pem -i boot.img -v boot.sig
    mtype -i boot.img ::/system.txt >system.txt
    mapfile -t image <system.txt
    [[ ${image[0]} == "https://signage.test/pi$model/system-${image[1]:0:16}.squashfs" ]]
    hash=$(fetch "${image[0]}" | sha256sum)
    [[ ${hash%% *} == "${image[1]}" ]]
done
for path in /screen1 /screen2 /pi5/boot.img /pi4/other /pi4/system-0123456789abcdef.squashfs; do
    [[ $(fetch -o /dev/null -w '%{http_code} %{redirect_url}' "http://signage.test$path") == "308 https://signage.test$path" ]]
done
for n in 1 2; do
    fetch "https://signage.test/screen$n" | grep -Fq "<h1>Screen $n</h1>"
done
echo 'PASS: signed Pi 4 HTTP and Pi 5 HTTPS boot, shared OS, redirects and both screens.'
