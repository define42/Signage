# Run Signage on a DigitalOcean Droplet

Use one Linux Droplet, one public DNS name and the [Droplet Compose file](../compose.droplet.yaml). Docker builds both boot images and one shared OS. A single Go service signs the images at startup, serves both ports and manages HTTPS with CertMagic. Each cold boot transfers roughly 455 MiB per board.

| Public port | What it serves |
| --- | --- |
| TCP 80 | Let's Encrypt HTTP-01 challenges and Pi 4 firmware downloads of `/pi4/boot.img` and `/pi4/boot.sig`. Other requests redirect to HTTPS. |
| TCP 443 | Pi 5 boot files, both boards' OS downloads, both screens and `/healthz`. |

Docker maps ports 80 and 443 to 8080 and 8443 inside the container. Keep the internal ports closed to the internet. The Pi 4 verifies the signature with a public key in EEPROM. HTTP still allows someone on the network to replay an older signed image.

## 1. Prepare the host

Use a current Linux installation with Docker Engine and the Docker Compose v2 plugin. An AMD64 host works. No ARM runner is required. Allow space for Docker layers, downloaded packages and the unpacked OS. Check `df -h` and `docker system df` before rebuilding on a small disk.

Allow inbound TCP 80 and 443 in the cloud firewall. Keep port 80 publicly reachable for certificate issuance and renewal. Limit SSH to your administrative network. For a new hostname, point the DNS A record directly at the Droplet. For an existing hostname, wait until step 3 to move DNS. Remove stale AAAA records or configure IPv6 correctly.

Allow outbound HTTPS from the Droplet to `cvefeed.io` for Screen 1 and to `api.adsb.lol`, `ais.openwaters.io`, `opendataapi.dmi.dk` and `tiles.yr.no` for Screen 2. The Pi needs outbound HTTPS to `tile.openstreetmap.org` and `api.adsbdb.com` for the [map and airport codes](../README.md#built-in-displays).

For an existing checkout, run `git fetch origin`, `git switch main` and `git pull --ff-only`. Keep your `.env` and compare it with the [template](../deploy/droplet.env.example). Use the following commands only for a new installation.

```sh
git clone --branch main https://github.com/define42/Signage.git
cd Signage
cp deploy/droplet.env.example .env
nano .env
```

Set the same origin on the Droplet and both Pi setup cards. The Pi 4 firmware automatically uses that host on HTTP port 80. The Pi 5 uses HTTPS on port 443.

```dotenv
SIGNAGE_ORIGIN=https://signage.example.org
```

Use an HTTPS origin without a path, credentials or port number. If you previously set `SIGNAGE_PI4_BOOT_HOST` to this same host and `SIGNAGE_HTTP_PORT=80`, you can remove both lines without changing the EEPROM. Set any [custom page paths, HDMI outputs, time zone and NTP server](../README.md#configuration) before building.

Personal use of the ship map works without a key. For a business display, arrange [Open Waters commercial access](https://openwaters.io/ais/pricing/) through a plan with area coverage or a qualifying receiver contribution. Set the optional `SIGNAGE_OPENWATERS_TOKEN` only in the Droplet’s `.env`. Keep it off the Pi setup cards.

Mount Screen 1 clockwise with its original top edge on the right. Leave Screen 2 in landscape. The default `SIGNAGE_SCREEN_1_MOUNT=clockwise` also applies to existing installations. If you turn the first monitor the other way, set `SIGNAGE_SCREEN_1_MOUNT=counterclockwise` in the Droplet's `.env`. Use `none` to disable rotation. For a setting change alone, run `docker compose -f compose.droplet.yaml up -d --wait`. The Pi can keep running.

The server accepts the [Let's Encrypt Subscriber Agreement](https://letsencrypt.org/repository/) automatically when registering an account. Review the terms before starting it. To supply an optional account email, set `SIGNAGE_ACME_EMAIL` in the Droplet's `.env`.

## 2. Install the boot signing key

**Reuse the original RSA-2048 signing key** so installed boards still trust the boot images. Use your backed-up `private/signing.pem` from the original setup. If your backup is a base64 file, decode it privately to PEM first. If you have lost the signing key, a new key requires reprovisioning the boards.

For a new fleet, run `./generate-key.sh` once on a trusted administration machine and back up the key pair securely. Give every Pi setup card a trusted copy of `private/public.pem`. Transfer only the required private PEM to the server through a secure channel. Keep the private key out of Git, build arguments and `.env`.

Skip this installation if the correct `private/droplet.pem` is already in place. Otherwise run the following in the Droplet checkout with the path to the transferred PEM. These commands assume rootful Docker without user namespace remapping. The Go container reads the file as UID 65532.

```sh
install -d -m 0700 private
sudo install -o 65532 -g 65532 -m 0400 /path/to/signing.pem private/droplet.pem
```

Compose mounts this file read-only at `/run/secrets/signing.pem` and sets `SIGNAGE_BOOT_KEY_FILE`. At startup Go verifies each image's build digest and signs it once. Keep this key separate from the TLS keys that CertMagic manages.

## 3. Build and start

Run these commands from the repository root. Build before moving DNS or stopping a running service. The first build can take several minutes.

```sh
docker compose -f compose.droplet.yaml config --quiet
docker compose -f compose.droplet.yaml build web
```

### Migrating an existing deployment

- **Same Droplet with the previous gateway** — For the dedicated `signage-droplet` project, run `docker compose -f compose.droplet.yaml down --remove-orphans` with the updated Compose file. This removes the old containers, including the gateway, to release ports 80 and 443. It keeps existing volumes for rollback. CertMagic requests a fresh certificate in its own volume.
- **Moving a hostname** — Record the previous DNS values, point the domain at the new host and keep the previous deployment available. Schedule the change outside kiosk restarts. Allow time for DNS propagation and certificate issuance.

### Start the server

```sh
docker compose -f compose.droplet.yaml up -d --wait
docker compose -f compose.droplet.yaml ps
docker compose -f compose.droplet.yaml logs --tail 60 web
```

**The Compose health check only fetches `/pi4/boot.sig` over local HTTP.** The server can report healthy while CertMagic is still obtaining its certificate. Check the logs for issuance, then verify HTTPS below.

The named volume `certmagic_data` at `/data` retains certificates, private keys and ACME account state across container replacements. Protect this volume. Use `docker compose -f compose.droplet.yaml down` without `--volumes`.

## 4. Check the public endpoints

Run from the same network as the Pis. Use the actual hostname below. Leave redirect following disabled for these checks.

```sh
host=signage.example.org
curl -I "http://$host/pi4/boot.sig"
curl -I "http://$host/pi4/boot.img"
curl -I "https://$host/pi5/boot.sig"
curl -I "https://$host/pi5/boot.img"
curl -I "http://$host/screen1"
curl -fsS "https://$host/healthz"
```

Expect four 200 responses with content lengths, then a 308 redirect to HTTPS and an `ok` health response. Over HTTPS, check the [two displays](../README.md#built-in-displays) at `/screen1` and `/screen2`. Check that Screen 2 shows aircraft with flight labels and unlabeled ship markers on the same map. For an upright view of the CVEs on a laptop, open `/screen1?mount=none`. On each board follow the [Pi verification and EEPROM steps](pi-setup.md#docker-build-on-the-droplet). The full check verifies the signed image, the embedded OS URL and the downloaded OS digest.

- **Pi 4** — If moving from a LAN relay, prepare its EEPROM again with the Droplet hostname and port 80. The signed boot image points to the HTTPS OS URL.
- **Pi 5** — Recheck the root CA with `sudo ./check-server.sh --remote` on the setup card after migration and after certificate renewals. CertMagic requests a Let's Encrypt certificate and prefers a chain to ISRG Root X1. That preference is not guaranteed. If the chain no longer validates against the EEPROM root, verify the new root before updating the EEPROM. A hostname change also requires new EEPROM settings.

Retain the previous deployment until both boards have cold-booted successfully. To recover during the change, restore the previous DNS records and matching bootloader settings.

## Updates

Updating Git alone does not deploy this stack. Review the incoming changes before running the following commands in the Droplet checkout.

```sh
git pull --ff-only
docker compose -f compose.droplet.yaml up -d --build --wait
```

To refresh cached Debian and Raspberry Pi packages, run `docker compose -f compose.droplet.yaml build --pull --no-cache web` before starting the server. Repeat the public and signature checks before restarting kiosks. Keep the previous Git revision, configuration, signing key and a copy of the last working image for rollback.
