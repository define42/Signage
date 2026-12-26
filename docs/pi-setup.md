# Build and boot the Pi

Use a stock Raspberry Pi 5 Model B, ideally with at least 4 GB of RAM, wired Ethernet with IPv4 DHCP and DNS, two micro-HDMI cables and a suitable power supply. Keep a temporary Raspberry Pi OS Lite 64-bit SD card for setup and recovery.

The Pi firmware downloads a signed FAT image containing the kernel and initramfs. The initramfs downloads a compressed Debian system and checks its SHA-256 digest against the value in the signed boot image. It mounts the system read-only with a writable layer in RAM. Allow for about 430 MiB of transfer per Pi on every cold boot. The exact size changes with package updates. The web server must be reachable at startup.

## Clock synchronization

After DHCP, the initramfs sends an SNTP request directly from the Pi to `time.cloudflare.com` on UDP port 123. It sets the clock before downloading the OS so HTTPS can validate newly issued certificates. To use a trusted local NTP server, set `SIGNAGE_NTP_SERVER` to its hostname or IPv4 address at build time, then rebuild and reboot. Changing this setting alone requires no EEPROM update. The running OS continues to use `systemd-timesyncd`.

The early request is unauthenticated. If DNS or NTP fails, the Pi waits at most eight seconds for synchronization and continues with the local clock or the signed build timestamp, whichever is later. It also rejects a time earlier than the build. HTTPS certificate checks remain enabled, so a stale fallback clock can prevent boot after a certificate renewal.

The firmware downloads `boot.img` and `boot.sig` before this code runs. An RTC battery can help keep time through power loss and NTP outages. The initramfs cannot fix a clock problem during the earlier firmware download.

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
git clone https://github.com/define42/Signage.git
cd Signage
cp .env.example .env
nano .env
```

Set `SIGNAGE_ORIGIN` to the server's public address without a port or path. For App Platform, use the HTTPS address of the [initial deployment](../README.md#deploy-on-digitalocean-app-platform). Keep credentials out of page URLs. Anyone can download the OS and read them.

Every Pi uses the same image. To find the hardware serial before provisioning, run the following on the Pi. Keep all 16 hexadecimal digits, including leading zeroes.

```sh
tr '\0' '\n' </proc/device-tree/serial-number
```

The kiosk adds this serial to both screen URLs automatically. Leave `device` out of the configured paths. To assign messages or check online status, set the [optional runtime variables](../README.md#identify-each-pi) on the web server only. An existing kiosk needs one updated image and a reboot to start reporting its ID. Its bootloader settings can stay in place.

## 3. Build and verify the image

Choose one method below. For a new App Platform deployment, use the Docker build. The alternative lets you keep the signing key offline.

### DigitalOcean App Platform

The Dockerfile builds the entire Pi 5 boot image and Chromium system on the standard AMD64 builder. It verifies Debian’s signed package index, unpacks ARM64 packages and fetches the matching kernel, drivers and device trees from Raspberry Pi’s signed repository. It then builds the SquashFS system, initramfs and FAT boot image. It needs no ARM runner, privileged mounts or separate artifact host.

1. On the temporary SD card, run `sudo ./generate-key.sh`. This creates an RSA-2048 key pair or reuses the existing pair. **Back up `private/` securely**. A Pi already provisioned with a particular public key needs the matching signing key for future builds.
2. In DigitalOcean, open the **web** component's [environment variables](https://docs.digitalocean.com/products/app-platform/how-to/use-environment-variables/). Set the following values together. The checked-in app spec intentionally starts in pages-only mode so you can get the public URL.

   | Variable | Scope | Value |
   | --- | --- | --- |
   | `SIGNAGE_BUILD_PI` | Build time | `1` |
   | `SIGNAGE_ORIGIN` | Build time | The same literal HTTPS origin as in `.env`. Docker builds cannot resolve `${APP_URL}`. |
   | `SIGNAGE_NTP_SERVER` | Build time, optional | Defaults to `time.cloudflare.com`. Use a hostname or IPv4 address without a scheme or port. |
   | `SIGNAGE_RELEASE_URL` | Omit | Remove any old value. The Docker Pi build ignores this variable. |
   | `SIGNAGE_BOOT_KEY_B64` | **Run time only, encrypted** | The single line from `sudo base64 -w0 private/signing.pem` |

   Run the base64 command only in a private terminal. Treat its output as the private key. Never paste it into Git, the app spec, build arguments or logs. If you customized page paths, HDMI names or time zone, set the same values as build-time variables. The container listens on 8080 and the Pi connects on HTTPS port 443.
   If a build asks for a URL ending in `/release-<id>`, check the **web** settings even if you set the variables at app level. [Component values take precedence](https://docs.digitalocean.com/support/why-are-my-app-platform-environment-variables-not-updating/). Remove `SIGNAGE_RELEASE_URL` at both levels and confirm the component has `SIGNAGE_BUILD_PI=1`.
3. Save and redeploy. At startup the Go server checks the packaged boot image's SHA-256, signs it once and serves `/pi5/boot.sig` from memory. It refuses to start this image with a missing or invalid key. The key stays out of the Docker build and both images. Anyone who can change the running code could access the secret or sign a new OS. Restrict write access to the app and its auto-deployed branch.
4. On the Pi, use the commands below. The check verifies the signed boot image with the local public key, then checks the exact URL, size and digest of the downloaded OS against its signed manifest. It also checks both screen URLs.

```sh
sudo ./check-server.sh --remote
sudo ./prepare-eeprom.sh
sudo cat private/boot.conf
```

For HTTPS, review the printed root CA and its fingerprint. Proceed to [step 4](#4-configure-the-bootloader-once) after the checks pass. Future pushes to `main` use the configured build settings. Preserve the environment settings and encrypted secret when reapplying an app spec.

### Alternative build on a Pi with local signing

On the temporary SD card, install the additional build tools and run the local builder.

```sh
sudo apt install mmdebstrap debian-archive-keyring squashfs-tools dosfstools initramfs-tools-core
sudo ./build.sh
```

This uses a clean Debian ARM64 system and the running Pi's kernel, modules and overlays. It writes the signed release to `release-<id>/`. **Back up `private/` securely. Never publish it.** Choose the publishing method for your server and complete the release check below.

#### App Platform with a prebuilt release

Keep `SIGNAGE_BUILD_PI=0` and omit the signing secret. The Docker build can download the three public artifacts from a versioned HTTPS directory and package them in the image.

1. Upload only `boot.img`, `boot.sig` and `system-<id>.squashfs` to a public HTTPS directory ending in `/release-<id>`. Use the 16 lowercase hex digits printed by the builder. A public Spaces bucket or GitHub release works. Anyone with the URL can download the files, including the URLs embedded in the OS. Keep all private material off the server.
2. In your app's **web** component, set the [build-time environment variable](https://docs.digitalocean.com/products/app-platform/how-to/use-environment-variables/) `SIGNAGE_RELEASE_URL` to that directory's full public URL. Use a URL without credentials or query parameters. For example, a GitHub release tagged `release-0123456789abcdef` would use `https://github.com/define42/Signage/releases/download/release-0123456789abcdef`.
3. Save and rebuild the deployment. The build checks that the image matches the digest in its signature file and that the system checksum starts with the release ID. The Pi verifies the signature and the full system checksum during boot. Use a new release URL for each upgrade so the Docker cache cannot reuse old files. To roll back, restore the previous URL and rebuild.

Keep `SIGNAGE_ORIGIN` pointed at the deployed app. The release URL is only for fetching a prebuilt release. The checked-in spec omits it. If you reapply the spec, preserve the release URL in your local copy or set it again in the control panel.

#### Docker Compose

Start the [HTTP container](../README.md#start-the-http-server-with-docker-compose) on the server. Copy the contents of the new release directory to the server's `Signage/boot/` folder. This folder is already mounted into the container. Use the actual release name printed at build time. For example, with one release on the Pi and a server checkout in the deployment user's home directory, run the following from the Pi.

```sh
scp release-*/system-*.squashfs deploy@server:Signage/boot/
scp release-*/boot.img release-*/boot.sig deploy@server:Signage/boot/
```

#### Verify the locally signed release

The server should now serve these files under `/pi5/`.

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

The check downloads and compares all three files and tests both page URLs. For HTTPS it also records the verified root CA in `private/ca.pem`. Confirm that the printed issuer is the one you expect. The preparation step saves the original settings in `private/original.conf` and builds `private/pieeprom.bin` with the public signing key and optional HTTPS trust root. Neither script writes the Pi firmware.

## 4. Configure the bootloader once

Use this procedure on a stock board without customer Secure Boot or custom EEPROM provisioning. Leave the OTP settings and SIGNED_BOOT alone. Check that the generated config contains `BOOT_ORDER=0xf71`, the intended host and port, and `HTTP_PATH=pi5`. For HTTPS, check port 443 and the CA hash. SD boot has priority for recovery.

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

- **Return to Pi OS** by powering down, reinserting the rescue SD card and starting up. If the bootloader itself needs recovery, use Raspberry Pi Imager's Pi 5 bootloader recovery utility and restore your settings.
- **Update Chromium or the OS** regularly. For a Docker-built Pi, force a rebuild with the build cache cleared to refresh Debian packages and the Pi kernel. Reuse the signing key and repeat `sudo ./check-server.sh --remote`. For a locally signed release, rebuild on the updated rescue SD card and update the App Platform release URL if applicable. With Compose, upload the new system file first and replace the matching boot image and signature together during a maintenance window. Keep the previous release for rollback. Recheck the new release, then reboot the kiosk.
- **After a stock EEPROM update** the custom key or CA may be lost. Prepare and apply the custom EEPROM again. If the web server changes its root CA, verify the new chain, archive the previous CA file and repeat steps 3 and 4.
- **If firmware downloads fail**, check Ethernet, DHCP, DNS, HTTP response codes, the CA and the matched boot image and signature. Check App Platform runtime logs or run `docker compose logs -f web` on the server. Expect requests for both boot files followed by the versioned system file. A checksum mismatch causes a retry via reboot.
- **If one screen stays black**, test that URL without signing in. The kiosk retries failed startup requests after ten seconds. Check both cables and display detection. Swap cables or adjust the output names in `.env` and rebuild if needed. A page that later loses its data connection should handle its own reconnect.
- Browser kiosk mode is a presentation feature. Restrict physical access to USB and the SD slot if guests can reach the device.

## References

- [Raspberry Pi HTTP boot, keys and certificates](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#http-boot)
- [Raspberry Pi boot image and initramfs settings](https://www.raspberrypi.com/documentation/computers/config_txt.html#boot_ramdisk)
- [Raspberry Pi EEPROM updater](https://github.com/raspberrypi/rpi-eeprom/blob/master/rpi-eeprom-update)
- [Debian initramfs-tools](https://manpages.debian.org/trixie/initramfs-tools-core/initramfs-tools.7.en.html)
