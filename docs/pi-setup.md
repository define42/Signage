# Build and boot the Pi

Use a stock Raspberry Pi 4 Model B or Raspberry Pi 5 Model B, ideally with at least 4 GB of RAM, wired Ethernet with IPv4 DHCP and DNS, two micro-HDMI cables and a suitable power supply. Keep a temporary Raspberry Pi OS Lite 64-bit SD card for setup and recovery.

The firmware downloads a signed FAT image containing the board's kernel, device tree and initramfs. The initramfs downloads a compressed Debian system and checks its SHA-256 digest against the value in the signed boot image. It mounts the system read-only with a writable layer in RAM. Allow about 455 MiB per Pi on each cold boot with a Docker build. The exact size changes with package updates. The web server must be reachable at startup.

| Board | Firmware path | Boot image contents |
| --- | --- | --- |
| Pi 4 Model B | `/pi4/` | `kernel8.img`, BCM2711 device tree, `start4.elf`, `fixup4.dat`, GENET Ethernet support |
| Pi 5 Model B | `/pi5/` | `kernel_2712.img`, BCM2712 device trees, RP1 Ethernet support |

Both boards can boot directly from the Go server using signed HTTP on a trusted LAN. For HTTPS, the [Raspberry Pi bootloader requirements](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#http-boot) limit custom CA certificates to BCM2712. The Pi 5 supports direct HTTPS boot. A Pi 4 needs an HTTP source for the initial two signed files. The [Droplet setup](droplet.md) serves these directly on port 80. The Pi 4 verifies the image signature, synchronizes its clock and uses HTTPS for the OS and both screens.

**Direct HTTP boot requires a signed image even when Secure Boot is off.** For a custom server, the bootloader verifies `boot.img` against `boot.sig` using the public key in EEPROM. The Droplet signs the image automatically. Leave `SIGNED_BOOT` and OTP settings unchanged.

## Clock synchronization

After DHCP, the initramfs sends an SNTP request directly from the Pi to `time.cloudflare.com` on UDP port 123. It sets the clock before downloading the OS so HTTPS can validate newly issued certificates. To use a trusted local NTP server, set `SIGNAGE_NTP_SERVER` to its hostname or IPv4 address at build time, then rebuild and reboot. Changing this setting alone requires no EEPROM update. The running OS continues to use `systemd-timesyncd`.

The early request is unauthenticated. If DNS or NTP fails, the Pi waits at most eight seconds for synchronization and continues with the local clock or the signed build timestamp, whichever is later. It also rejects a time earlier than the build. HTTPS certificate checks remain enabled, so a stale fallback clock can prevent boot after a certificate renewal.

The firmware downloads `boot.img` and `boot.sig` before this code runs. On a Pi 5 an optional RTC battery can help through power loss and NTP outages. The initramfs cannot fix a clock problem during the earlier firmware download.

## 1. Prepare the temporary SD card

Start the Pi from a fresh **Raspberry Pi OS Lite 64-bit, Debian 13 Trixie** card with at least 8 GB free. Install the verification and EEPROM tools, then reboot.

```sh
sudo apt update
sudo apt full-upgrade
sudo apt install git mtools rpi-eeprom python3-pycryptodome openssl xxd curl ca-certificates
sudo reboot
```

## 2. Configure the Pi

Clone the project on the temporary SD card and edit the [configuration](../README.md#configuration).

```sh
git clone --branch main https://github.com/define42/Signage.git
cd Signage
cp deploy/droplet.env.example .env
nano .env
```

For a Droplet, set the same HTTPS origin on both models and match the [server’s display settings](droplet.md).

```dotenv
SIGNAGE_ORIGIN=https://signage.example.org
```

The Pi 4 setup scripts use the same host on HTTP port 80 for the signed boot files. Pi 5 uses HTTPS on port 443. For a trusted LAN with a plain HTTP server, start from `.env.example` instead. Keep credentials out of page URLs. Anyone can download the OS and read them.

The scripts detect the board automatically. Leave `SIGNAGE_PI_MODEL` unset on the Pi. To check a release from another Linux machine with the verification tools and public key, run `SIGNAGE_PI_MODEL=4 ./check-server.sh --remote` or use `5`. Native builds and EEPROM preparation reject a model that differs from the hardware.

### Optional relay for HTTPS-only hosting

Skip this section for the Droplet, Pi 5 or a direct HTTP origin. If your hosting provider forces HTTPS for all requests, run a second instance of the Go server on a computer that is already running on the Pi's LAN. Give it a stable address. One relay can serve multiple Pi 4 boards.

1. On the **LAN host**, clone this repository. In its own `.env`, set the actual HTTPS origin and port as shown below. Leave the boot signing key off this machine.

   ```dotenv
   SIGNAGE_PI4_RELAY_ORIGIN=https://signage.example.org
   SIGNAGE_HTTP_PORT=8080
   ```

   Run `docker compose up -d --build --wait`. Restrict access to your trusted LAN. This mode serves `/healthz` and forwards only `/pi4/boot.img` and `/pi4/boot.sig` over verified HTTPS. The upstream must return uncompressed files with a content length and no redirects. Keep this relay setting off the main server.

2. On the **Pi 4 setup card**, use the same public origin, the relay's actual LAN address and the published HTTP port.

   ```dotenv
   SIGNAGE_ORIGIN=https://signage.example.org
   SIGNAGE_PI4_BOOT_HOST=192.168.1.50
   SIGNAGE_HTTP_PORT=8080
   ```

3. Continue with step 3. Once the images are deployed, `check-server.sh` verifies the two files through the relay against your public key, then downloads the OS and checks the pages directly over HTTPS. The bootloader verifies the signature on each boot. The relay needs to be available each time the Pi starts.

## 3. Build and verify the image

### Docker build on the Droplet

Complete the [Droplet setup](droplet.md) first. Docker builds two kernels, two boot images and one shared OS. Both models use the same signing key. On the temporary SD card, place the matching trusted **public** key at `private/public.pem`. Keep the private key off the setup card. If the board already trusts this deployment's signing key, reuse that public key.

```sh
sudo ./check-server.sh --remote
sudo ./prepare-eeprom.sh
sudo cat private/boot.conf
```

The check verifies the signed image, the model-specific OS URL, the size and SHA-256 digest of the downloaded OS, and both screen URLs. On a Pi 4 it fetches only the initial signed pair over HTTP. On a Pi 5 it also saves the verified root CA in `private/ca.pem`. Check its issuer and fingerprint. The preparation command saves the original settings in `private/original.conf` and builds `private/pieeprom.bin` without flashing it.

Proceed to [step 4](#4-configure-the-bootloader-once) after the checks pass.

### Alternative build on a Pi with local signing

On the temporary SD card, install the additional build tools and run the local builder.

```sh
sudo apt install mmdebstrap debian-archive-keyring squashfs-tools dosfstools initramfs-tools-core
sudo ./build.sh
```

This builds for the detected board only, using a clean Debian ARM64 system and the running Pi's kernel, modules and overlays. It writes the signed release to `release-<id>/`. For both models, build once on each and publish the resulting releases separately. **Back up `private/` securely. Never publish it.** Choose the publishing method for your server and complete the release check below.

#### Optional Docker build with prebuilt releases

For a standalone Docker build with `SIGNAGE_BUILD_PI=0`, use the build arguments `SIGNAGE_RELEASE_URL` for Pi 5 and `SIGNAGE_PI4_RELEASE_URL` for Pi 4. Each takes a full HTTPS URL to a public directory ending in `/release-<id>` with the three artifacts listed below. Use versioned URLs without credentials or query parameters. This option uses pre-signed releases. The Droplet Compose file builds both images from source instead.

#### Docker Compose

Start the [HTTP container](../README.md#start-the-http-server-with-docker-compose) on the server. The server mounts `Signage/boot/` read-only. With one release on the Pi and a server checkout in the deployment user's home directory, run the following on the matching build board.

```sh
# Pi 4
ssh deploy@server 'mkdir -p Signage/boot/pi4'
scp release-*/system-*.squashfs deploy@server:Signage/boot/pi4/
scp release-*/boot.img release-*/boot.sig deploy@server:Signage/boot/pi4/
```

```sh
# Pi 5
scp release-*/system-*.squashfs deploy@server:Signage/boot/
scp release-*/boot.img release-*/boot.sig deploy@server:Signage/boot/
```

#### Verify the locally signed release

The server should now serve these files under `/pi4/` or `/pi5/` as appropriate.

| File | Contents |
| --- | --- |
| `boot.img` | Boot partition with the Pi kernel and early system |
| `boot.sig` | Signature for that exact boot partition |
| `system-<id>.squashfs` | Compressed operating system and Chromium |

On the Pi, use the specific check command printed by the builder. The wildcard below works when there is one release.

```sh
sudo ./check-server.sh release-*
sudo ./prepare-eeprom.sh
sudo cat private/boot.conf
```

The check downloads and compares all three files and tests both page URLs. For direct Pi 5 HTTPS boot it also records the verified root CA in `private/ca.pem`. Confirm that the printed issuer is the one you expect. The preparation step saves the original settings in `private/original.conf` and builds `private/pieeprom.bin` with the public signing key and optional HTTPS trust root. Neither script writes the Pi firmware.

## 4. Configure the bootloader once

Use this procedure on a stock board without customer Secure Boot or custom EEPROM provisioning. Leave the OTP settings and SIGNED_BOOT alone. Always prepare the EEPROM on the target board. Never transfer a prepared binary between models. Check for `BOOT_ORDER=0xf71`, the intended host and port, and `HTTP_PATH=pi4` or `HTTP_PATH=pi5` as appropriate. For a Pi 4 on the Droplet, check the public hostname and `HTTP_PORT=80`. For direct Pi 5 HTTPS boot, check port 443 and the CA hash. SD boot has priority for recovery.

**The next step updates the bootloader.** Keep the SD card installed and maintain stable power through the reboot.

```sh
sudo rpi-eeprom-update -d -f ./private/pieeprom.bin
sudo reboot
```

Back in Pi OS, verify the live settings and shut down.

```sh
sudo rpi-eeprom-config
sudo poweroff
```

Disconnect power once shut down, remove the SD card, connect both powered displays and Ethernet, then power on. The Pi should load the system and show one full-screen page on each display. On the example pages, check that each card's printed pixel dimensions match its screen mode.

## Maintenance and recovery

- **Return to Pi OS** by powering down, reinserting the rescue SD card and starting up. If the bootloader itself needs recovery, use Raspberry Pi Imager's bootloader recovery utility for your exact board and restore your settings.
- **Update Chromium or the OS** regularly. For a Docker-built Pi, force a rebuild with the build cache cleared to refresh Debian packages and the Pi kernel. Reuse the signing key and repeat `sudo ./check-server.sh --remote`. For a locally signed release, rebuild on the updated rescue SD card. With local Compose, upload the new system file first and replace the matching boot image and signature together during a maintenance window. Keep the previous release for rollback. Recheck the new release, then reboot the kiosk.
- **After a stock EEPROM update** the custom key or CA may be lost. Prepare and apply the custom EEPROM again. For direct Pi 5 HTTPS boot, if the web server changes its root CA, verify the new chain, archive the previous CA file and repeat steps 3 and 4.
- **Pi 4 OS URL mismatch** — Set `SIGNAGE_ORIGIN` to the same **HTTPS** origin used to build the Droplet image. Check for an exported variable overriding `.env`. Only the first two requests use HTTP. The checker displays the URL from the verified image and the expected URL, and stops if they differ.
- **Older EEPROM tools** — If you see `Illegal option -v`, update your Signage checkout and rerun `./check-server.sh --remote`. Current scripts verify the RSA signature with OpenSSL and `xxd`. A successful download check does not update the bootloader. If `rpi-eeprom-config` lacks `--pubkey` or `sudo rpi-eeprom-update -l` selects Pi 4 firmware older than 2022-03-10, use a current Raspberry Pi OS setup card before preparing the EEPROM.
- **If firmware downloads fail**, check Ethernet, DHCP, DNS, HTTP response codes, the CA and the matched boot image and signature. On the Droplet, run `docker compose -f compose.droplet.yaml logs --tail 100 web`. Expect requests for both boot files followed by the versioned system file. A checksum mismatch causes a retry via reboot.
- **If one screen stays black**, test that URL without signing in. The kiosk retries failed startup requests after ten seconds. Check both cables and display detection. Swap cables or adjust the output names in `.env` and rebuild if needed. A page that later loses its data connection should handle its own reconnect.
- Browser kiosk mode is a presentation feature. Restrict physical access to USB and the SD slot if guests can reach the device.

## References

- [Raspberry Pi HTTP boot, keys and certificates](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#http-boot)
- [Raspberry Pi boot image and initramfs settings](https://www.raspberrypi.com/documentation/computers/config_txt.html#boot_ramdisk)
- [Raspberry Pi EEPROM updater](https://github.com/raspberrypi/rpi-eeprom/blob/master/rpi-eeprom-update)
- [Debian initramfs-tools](https://manpages.debian.org/trixie/initramfs-tools-core/initramfs-tools.7.en.html)
