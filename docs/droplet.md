# Run Signage on a DigitalOcean Droplet

Use one Linux Droplet, one public DNS name and the [Droplet Compose file](../compose.droplet.yaml). Docker builds both boot images and one shared OS. The Go server signs the images at startup. There is no separate LAN relay. Each cold boot transfers roughly 455 MiB per board.

| Public port | What it serves |
| --- | --- |
| TCP 80 | Pi 4 firmware requests for `/pi4/boot.img` and `/pi4/boot.sig`. Other application requests redirect to HTTPS. |
| TCP 443 | Pi 5 boot files, both boards' OS downloads, both screens and `/healthz`. |

Caddy manages certificates and forwards requests to the Go service at `web:8080` on the private Compose network. Leave 8080 closed to the internet. The Pi 4 verifies the signature with a public key in EEPROM. HTTP still allows someone on the network to replay an older signed image. Restrict HTTP access to kiosk networks where practical, keeping certificate validation reachable.

## 1. Prepare the host

Use a current Linux installation with Docker Engine and the Docker Compose v2 plugin. An AMD64 host works. No ARM runner is required. Allow space for Docker layers, downloaded packages and the unpacked OS. Check `df -h` and `docker system df` before rebuilding on a small disk.

Allow inbound TCP 80 and 443 in the cloud firewall. Limit SSH to your administrative network. Use a DNS A record pointing directly at the Droplet. Remove stale AAAA records or configure IPv6 correctly. A proxy that forces redirects on the two HTTP paths will prevent Pi 4 boot.

When migrating an existing hostname, build the image before changing DNS. Keep the old host and record values available until both models pass their checks. Caddy can request the public certificate once DNS reaches the new host. Schedule the change outside kiosk restarts. Removing a repository spec does not disable auto-deploy on a running App Platform app.

```sh
git clone --branch droplet https://github.com/define42/Signage.git
cd Signage
cp deploy/droplet.env.example .env
nano .env
```

Replace the example hostname in both lines below, using your own domain. Keep the same three settings on the temporary Pi setup cards. The HTTP port here controls Pi 4 firmware. The Pi 5 automatically uses HTTPS on port 443.

```dotenv
SIGNAGE_ORIGIN=https://signage.example.org
SIGNAGE_PI4_BOOT_HOST=signage.example.org
SIGNAGE_HTTP_PORT=80
```

Keep `SIGNAGE_ORIGIN` free of paths, credentials and port numbers. Set any [custom page paths, HDMI outputs, time zone and NTP server](../README.md#configuration) before building. The Droplet Compose file sets `SIGNAGE_BUILD_PI=1` and leaves the image's `/srv/boot` directory intact.

## 2. Install the existing boot key

**Reuse the original RSA-2048 signing key** so installed boards still trust the boot images. Use your backed-up `private/signing.pem` from the original setup. If your backup is a base64 file, decode it privately to PEM first. If you have lost the signing key, a new key requires reprovisioning the boards.

For a new fleet, run `./generate-key.sh` once on a trusted administration machine and back up the key pair securely. Give every Pi setup card a trusted copy of `private/public.pem`. Transfer only the required private PEM to the server through a secure channel. Keep the private key out of Git, build arguments and `.env`.

Run the following in the Droplet checkout with the path to the transferred PEM. These commands assume standard rootful Docker without user namespace remapping. The Go container reads the file as UID 65532.

```sh
install -d -m 0700 private
sudo install -o 65532 -g 65532 -m 0400 /path/to/signing.pem private/droplet.pem
```

Compose mounts this file read-only at `/run/secrets/signing.pem` in the Go container. At startup Go verifies each image's build digest and signs it once. Caddy never receives the key. This setup uses `SIGNAGE_BOOT_KEY_FILE`. The existing base64 input remains available for other deployments. Supply only one key source.

## 3. Build and start

Run these from the repository root. The first build can take several minutes. The separate build command lets you prepare the image before moving DNS.

```sh
docker compose -f compose.droplet.yaml config --quiet
docker compose -f compose.droplet.yaml build web
docker compose -f compose.droplet.yaml up -d --wait
docker compose -f compose.droplet.yaml ps
docker compose -f compose.droplet.yaml logs --tail 60 gateway web
```

Wait for certificate issuance before testing. The named volumes retain certificates and ACME state across container replacements. Keep these volumes when stopping the stack. Use `docker compose -f compose.droplet.yaml down` without `--volumes`.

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

Expect four 200 responses with content lengths, then a 308 redirect to HTTPS and an `ok` health response. Open `/screen1` and `/screen2` over HTTPS. On each board follow the [Pi verification and EEPROM steps](pi-setup.md#docker-build-on-the-droplet). The full check verifies the signed image, the embedded OS URL and the downloaded OS digest.

- **Pi 4** — If moving from a LAN relay, prepare its EEPROM again with the Droplet hostname and port 80. The signed boot image points to the HTTPS OS URL.
- **Pi 5** — Compare the verified CA with the root already provisioned. The gateway uses Let's Encrypt and prefers ISRG Root X1. Certificate chains can change. If the root changes, verify the new CA before replacing the old trust root. A hostname change also requires new EEPROM settings.

Retain the previous deployment until both boards have cold-booted successfully. To recover during the change, restore the previous DNS records and matching bootloader settings.

## Updates

Updating Git alone does not deploy this stack. Review the incoming changes before running the following commands in the Droplet checkout.

```sh
git pull --ff-only
docker compose -f compose.droplet.yaml up -d --build --wait
```

To refresh cached Debian and Raspberry Pi packages, use `docker compose -f compose.droplet.yaml build --pull --no-cache web` before starting the services. If you edit the Caddyfile, recreate the gateway with `docker compose -f compose.droplet.yaml up -d --force-recreate gateway`. Repeat the public and signature checks before restarting kiosks. Keep the previous Git revision, configuration, signing key and a copy of the last working image for rollback.
