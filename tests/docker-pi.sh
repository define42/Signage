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
    --build-arg SIGNAGE_PI4_RELEASE_URL=https://signage.example.org \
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
for model in 4 5; do
    SIGNAGE_PI_MODEL=$model ./check-server.sh --remote
    if [[ $model == 4 ]]; then
        path=/srv/boot/pi4
        kernel=kernel8.img
        flavor=v8
        files=(bcm2711-rpi-4-b.dtb start4.elf fixup4.dat LICENCE.broadcom)
    else
        path=/srv/boot
        kernel=kernel_2712.img
        flavor=2712
        files=(bcm2712-rpi-5-b.dtb)
    fi
    img="pi$model.img"
    docker cp "$container:$path/boot.img" "$img"
    fsck.fat -n "$img"
    for file in "$kernel" "${files[@]}" "overlays/vc4-kms-v3d-pi$model.dtbo" \
        overlays/overlay_map.dtb kiosk.gz config.txt cmdline.txt; do
        mdir -i "$img" "::/$file" >/dev/null
    done
    mtype -i "$img" ::/config.txt | grep -Fx "kernel=$kernel"
    mtype -i "$img" ::/system.txt >"pi$model.txt"
    mtype -i "$img" ::/kiosk.gz | gzip -dc >kiosk.cpio
    cpio -it --quiet <kiosk.cpio >contents
    grep -qx 'usr/bin/kiosk-rdate' contents
    grep -Eq "^usr/lib/modules/[^/]+-rpi-$flavor/modules.dep.bin$" contents
    [[ $(cpio -i --quiet --to-stdout etc/kiosk-ntp <kiosk.cpio) == "$ntp" ]]
    cpio -i --quiet --to-stdout etc/kiosk-root <kiosk.cpio | cmp - "pi$model.txt"
done
# Both signed manifests must contain the same OS digest and size.
cmp <(tail -n 2 pi4.txt) <(tail -n 2 pi5.txt)
[[ $(docker exec "$container" find /srv/boot -name '*.squashfs' | wc -l) == 1 ]]
echo 'PASS: signed Pi 4 and 5 boot images, model-specific initramfs and one shared OS.'
