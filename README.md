# Signage

Boot a Raspberry Pi 5 over Ethernet and show a different full-screen Chromium page on each HDMI display. A single nginx container serves the pages and the signed boot files. The Pi downloads the OS into RAM at startup, so the SD card can stay in a drawer after setup.

![Two virtual HDMI displays showing the included viewport test cards](docs/displays.png)

| Display | Pi connector | Default path |
| --- | --- | --- |
| 1 | HDMI 0, nearest USB-C | `/screen/1/` |
| 2 | HDMI 1 | `/screen/2/` |

Each browser has its own profile. The supervisor hides the cursor, disables screen blanking, waits for each page independently and restarts a browser if it exits. Profiles reset at reboot. Use pages that work without interactive sign-in.

## Deploy on DigitalOcean App Platform

[The app spec](.do/app.yaml) builds the Dockerfile from `main` and redeploys on push. It runs one paid `apps-s-1vcpu-0.5gb` web instance on port 8080. App Platform routes the whole site to nginx and checks `/healthz`.

With GitHub access configured in DigitalOcean and `doctl` authenticated, run these commands from the repository root. The second command creates the billable app.

```sh
doctl apps spec validate .do/app.yaml
doctl apps create --spec .do/app.yaml
```

Open the app's HTTPS URL to see screen one. Both test pages are bundled in the Docker image. To serve the signed Pi files on the same origin, follow [the App Platform release steps](docs/pi-setup.md#digitalocean-app-platform). Leave `SIGNAGE_RELEASE_URL` empty for a pages-only deployment.

## Start the HTTP server with Docker Compose

On a host with Docker and Docker Compose v2, clone the repository and create your local configuration.

```sh
git clone https://github.com/define42/Signage.git
cd Signage
cp .env.example .env
```

Set `SIGNAGE_ORIGIN` in `.env` to an address the Pi can reach, such as `http://192.168.1.50`. Keep the port in `SIGNAGE_HTTP_PORT`. Start the service and check the default HTTP endpoints.

```sh
docker compose up -d --build --wait
docker compose ps
curl -fsS http://localhost/healthz
curl -I http://localhost/screen/1/
curl -I http://localhost/screen/2/
```

The example pages work immediately. The boot files become available after you [build and publish the Pi image](docs/pi-setup.md). The health check covers nginx availability only. The Pi setup includes a separate byte-for-byte release check.

The container runs as the nginx user and listens on port 8080. Compose publishes it on port 80 by default, mounts both content directories read-only and restarts the server unless you stop it. With another host port, include it in the local test URLs. Run `docker compose down` to stop the service.

## Configuration

Use literal, unquoted `NAME=value` lines in `.env`. Copy the same settings to the Pi build machine. Environment variables override the file. The scripts read configuration from the repository root, even when called from another directory. Keep deployment-specific values out of Git.

| Variable | Purpose |
| --- | --- |
| `SIGNAGE_ORIGIN` | Required by the Pi tools. Use `http://` or `https://` and a DNS name or IPv4 address, with no path or port. |
| `SIGNAGE_HTTP_PORT` | Published port of the HTTP container. Defaults to 80. For plain HTTP the Pi uses this port too. |
| `SIGNAGE_CONTENT_DIR` | Directory of public pages on the server. Defaults to `./examples`. |
| `SIGNAGE_PAGE_1`, `SIGNAGE_PAGE_2` | Paths under the same origin. Defaults are `/screen/1/` and `/screen/2/`. |
| `SIGNAGE_OUTPUT_1`, `SIGNAGE_OUTPUT_2` | X11 output names. Defaults are `HDMI-1` and `HDMI-2`. |
| `SIGNAGE_TIMEZONE` | Time zone of the kiosk OS, default `Etc/UTC`. |

App Platform terminates TLS for you. With Compose, use a reverse proxy on port 443 for HTTPS and forward the site to the HTTP container. The Pi checks the public certificate chain. Serve the boot files directly, without redirects, compression, authentication or browser challenges. Use plain HTTP only on a trusted network.

### Publish content with Compose

- Place the public site in `SIGNAGE_CONTENT_DIR`. For the default routes, provide `screen/1/index.html` and `screen/2/index.html`. Use a dedicated public directory and keep it separate from the repository, keys and configuration.
- Put only the generated release files in `./boot/`. nginx serves them at `/pi5/`. Give the container read access to files and traversal access to directories. Modes 0644 and 0755 work for public content.
- Edit pages in place without rebuilding the image or restarting nginx. Have each page reload itself or poll for data if changes should appear on an already-open display. Re-run `docker compose up -d` after changing ports or mount paths.
- The Pi build embeds the URLs, display assignments and time zone. Rebuild the Pi release after changing them. Changes to the boot host, protocol, port or HTTPS trust root also require an EEPROM update.

## Pi setup and testing

See [Pi setup and recovery](docs/pi-setup.md) for the temporary SD card, signing, release publication, firmware steps and troubleshooting. No NFS server, TFTP service or custom DHCP options are required.

The [tests](tests/) cover configuration, FAT packaging, signature verification, HTTP delivery and display placement. The display supervisor has been tested with real Chromium on two virtual Xorg outputs. HTTP and HTTPS boot scripts have been exercised in an x86-64 VM using a small test OS. The full ARM64 build and physical Pi 5 boot still need hardware verification.

```sh
python3 tests/config.py
python3 tests/release.py
python3 tests/packaging.py
python3 tests/packaging.py --container
```

The packaging tests require Python 3, Bash, dosfstools, mtools, OpenSSL, xxd, curl and `rpi-eeprom-digest`. The container variant also requires Docker Compose. Run `python3 tests/displays.py` only in an isolated X server with two 1280 × 720 outputs named DUMMY0 and DUMMY1, Chromium, Openbox, xrandr, xset and wmctrl.
