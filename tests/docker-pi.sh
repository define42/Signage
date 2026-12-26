#!/usr/bin/env bash
# Full networked Docker build and boot file check using a throwaway key.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
work=$(mktemp -d)
image="signage-pi-test:$$"
cleanup() {
    if [[ -n ${container:-} ]]; then docker rm -f "$container" >/dev/null; fi
    docker image rm "$image" >/dev/null 2>&1 || true
    rm -rf -- "$work"
}
trap cleanup EXIT
cp generate-key.sh check-server.sh settings.sh "$work/"
port=${TEST_PORT:-19080}
ntp=${TEST_NTP_SERVER:-clock.example.org}
# A stale website address in App Platform must never trigger the release downloader.
docker build "$@" -t "$image" --build-arg SIGNAGE_BUILD_PI=1 \
    --build-arg SIGNAGE_RELEASE_URL=https://signage.example.org \
    --build-arg "SIGNAGE_NTP_SERVER=$ntp" \
    --build-arg SIGNAGE_ORIGIN=http://127.0.0.1 --build-arg "SIGNAGE_HTTP_PORT=$port" .
cd "$work"
./generate-key.sh
./generate-key.sh # Reuses the same key.
printf 'SIGNAGE_ORIGIN=http://127.0.0.1\nSIGNAGE_HTTP_PORT=%s\n' "$port" >.env
export NO_PROXY=127.0.0.1
export SIGNAGE_BOOT_KEY_B64
SIGNAGE_BOOT_KEY_B64=$(base64 -w0 private/signing.pem)
container=$(docker run --read-only -d -e SIGNAGE_BOOT_KEY_B64 -p "127.0.0.1:$port:8080" "$image")
unset SIGNAGE_BOOT_KEY_B64
curl -fsS --retry 8 --retry-all-errors --retry-delay 1 "http://127.0.0.1:$port/healthz" ||
    { docker logs "$container"; exit 1; }
./check-server.sh --remote
docker cp "$container:/srv/boot/boot.img" boot.img
fsck.fat -n boot.img
for file in kernel_2712.img bcm2712-rpi-5-b.dtb overlays/vc4-kms-v3d-pi5.dtbo kiosk.gz config.txt cmdline.txt; do
    mdir -i boot.img "::/$file" >/dev/null
done
mtype -i boot.img ::/kiosk.gz | gzip -dc >kiosk.cpio
cpio -it --quiet <kiosk.cpio >contents
grep -qx 'usr/bin/kiosk-rdate' contents
[[ $(cpio -i --quiet --to-stdout etc/kiosk-ntp <kiosk.cpio) == "$ntp" ]]
echo 'PASS: Docker-built Pi system, boot partition, runtime signing and delivery.'
