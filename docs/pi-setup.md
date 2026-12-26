# Build and boot the Pi

Use a stock Raspberry Pi 5 Model B, ideally with at least 4 GB of RAM, wired Ethernet with IPv4 DHCP and DNS, two micro-HDMI cables and a suitable power supply. Keep a temporary Raspberry Pi OS Lite 64-bit SD card for building and recovery.

The Pi firmware downloads a signed FAT image containing the kernel and initramfs. The initramfs downloads a compressed Debian system and checks its SHA-256 digest against the value in the signed boot image. It mounts the system read-only with a writable layer in RAM. Plan for hundreds of megabytes on every cold boot. The web server must be reachable at startup.

For unattended HTTPS cold starts, fit the Pi 5 clock battery and set the time before building. The initial download runs before normal network time sync. The build timestamp provides a lower bound that can become too old after a certificate renewal.

## 1. Prepare the temporary SD card

Start the Pi from a fresh **Raspberry Pi OS Lite 64-bit, Debian 13 Trixie** card with at least 8 GB free. Install the build tools and reboot so the running kernel matches the boot files.

```sh
sudo apt update
sudo apt full-upgrade
sudo apt install git mmdebstrap debian-archive-keyring squashfs-tools dosfstools mtools \
  initramfs-tools-core rpi-eeprom python3-pycryptodome openssl xxd curl ca-certificates
sudo reboot
```

## 2. Build the system

Clone the project on the Pi. Copy the server's `.env` to this checkout, or edit the supplied template to match the server's [configuration](../README.md#configuration).

```sh
git clone https://github.com/define42/Signage.git
cd Signage
cp .env.example .env
nano .env
sudo ./build.sh
```

The builder uses clean ARM64 Debian packages and the Pi's kernel, modules and display overlays. It writes the release to `release-<id>/` and stores signing material in `private/`. **Back up the private directory securely. Never publish it.** Keep credentials out of page URLs because the downloaded OS contains those URLs.

## 3. Publish and check the release

Start the [HTTP container](../README.md#start-the-http-server) on the server. Copy the contents of the new release directory to the server's `Signage/boot/` folder. This folder is already mounted into the container. Use the actual release name printed at build time. For example, with one release on the Pi and a server checkout in the deployment user's home directory, run the following from the Pi.

```sh
scp release-*/system-*.squashfs deploy@server:Signage/boot/
scp release-*/boot.img release-*/boot.sig deploy@server:Signage/boot/
```

The server should now serve exactly these files under `/pi5/`.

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
- **Update Chromium or the OS** by rebuilding regularly with the updated rescue SD card, the same settings and the same signing key. Upload the new versioned system file first. Replace the matching boot image and signature together during a maintenance window. Keep the previous release for rollback. Recheck the new release, then reboot the kiosk.
- **After a stock EEPROM update** the custom key or CA may be lost. Prepare and apply the custom EEPROM again. If the web server changes its root CA, verify the new chain, archive the previous CA file and repeat steps 3 and 4.
- **If firmware downloads fail**, check Ethernet, DHCP, DNS, HTTP response codes, the CA and the matched boot image and signature. Run `docker compose logs -f web` on the server. Expect requests for both boot files followed by the versioned system file. A checksum mismatch causes a retry via reboot.
- **If one screen stays black**, test that URL without signing in. The kiosk retries failed startup requests after ten seconds. Check both cables and display detection. Swap cables or adjust the output names in `.env` and rebuild if needed. A page that later loses its data connection should handle its own reconnect.
- Browser kiosk mode is a presentation feature. Restrict physical access to USB and the SD slot if guests can reach the device.

## References

- [Raspberry Pi HTTP boot, keys and certificates](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#http-boot)
- [Raspberry Pi boot image and initramfs settings](https://www.raspberrypi.com/documentation/computers/config_txt.html#boot_ramdisk)
- [Raspberry Pi EEPROM updater](https://github.com/raspberrypi/rpi-eeprom/blob/master/rpi-eeprom-update)
- [Debian initramfs-tools](https://manpages.debian.org/trixie/initramfs-tools-core/initramfs-tools.7.en.html)
