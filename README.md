# Signage

Boot a Raspberry Pi 5 over Ethernet and show a different full-screen Chromium page on each HDMI display. One Go HTTP server renders the display pages and streams the signed boot files. The Pi downloads the OS into RAM at startup, so the SD card can stay in a drawer after setup.

![Two virtual HDMI displays showing the included viewport test cards](docs/displays.png)

| Display | Pi connector | Default path | Short path |
| --- | --- | --- | --- |
| 1 | HDMI 0, nearest USB-C | `/screen/1/` | `/screen1` |
| 2 | HDMI 1 | `/screen/2/` | `/screen2` |

Both paths for each screen return HTML directly. Go renders the hostname, page path, screen number and HDMI label with [one HTML template](web/screen.html) and [shared CSS](web/screen.css). Only the live viewport measurement needs JavaScript. The template and stylesheet are embedded in the binary. Rebuild after editing them, or [mount your own pages](#publish-content-with-compose).

Each browser has its own profile. The supervisor hides the cursor, disables screen blanking, waits for each page independently and restarts a browser if it exits. Profiles reset at reboot. Use pages that work without interactive sign-in.

All boards can share one image. Each adds its hardware serial to both URLs at startup, so the server can [choose different content for each Pi and report which boards are online](#identify-each-pi).

## Deploy on DigitalOcean App Platform

[The app spec](.do/app.yaml) builds the Dockerfile from `main` and redeploys on push. It runs one paid `apps-s-1vcpu-0.5gb` web instance on port 8080. App Platform routes the whole site to the Go server and checks `/healthz`.

With GitHub access configured in DigitalOcean and `doctl` authenticated, run these commands from the repository root. The second command creates the billable app.

```sh
doctl apps spec validate .do/app.yaml
doctl apps create --spec .do/app.yaml
```

The initial deployment serves both display pages. To have App Platform build the Pi 5 OS too, follow the [Docker build and signing steps](docs/pi-setup.md#digitalocean-app-platform). On the **web** component, set `SIGNAGE_BUILD_PI=1` and the public HTTPS `SIGNAGE_ORIGIN` at build time. Add `SIGNAGE_BOOT_KEY_B64` as an encrypted runtime-only secret. The Docker Pi build ignores `SIGNAGE_RELEASE_URL`. No ARM runner or manual release upload is needed.

After deployment, the same Go service streams `/pi5/boot.img`, `/pi5/boot.sig` and the versioned OS image. The Pi still needs a [one-time bootloader setup](docs/pi-setup.md) with its public key and HTTPS trust root.

## Start the HTTP server with Docker Compose

On a host with Docker and Docker Compose v2, clone the repository and create your local configuration.

```sh
git clone https://github.com/define42/Signage.git
cd Signage
cp .env.example .env
```

Set `SIGNAGE_ORIGIN` in `.env` to an address the Pi can reach, such as `http://192.168.1.50`. Set `SIGNAGE_HTTP_PORT=8080` on both the server and the Pi build machine. Existing `.env` files override the default. Start the service and check the default HTTP endpoints.

```sh
docker compose up -d --build --wait
docker compose ps
curl -fsS http://localhost:8080/healthz
curl -I http://localhost:8080/screen/1/
curl -I http://localhost:8080/screen/2/
```

The built-in pages work immediately. The boot files become available after you [build and publish the Pi image](docs/pi-setup.md). The health check covers HTTP server availability only. The Pi setup includes a separate byte-for-byte release check.

The container runs as unprivileged UID 65532 and listens on port 8080. Compose publishes it on host port 8080 by default, mounts both content directories read-only and restarts the server unless you stop it. With another host port, include it in the local test URLs. Run `docker compose down` to stop the service.

## Configuration

Use literal, unquoted `NAME=value` lines in `.env`. Copy only the shared Pi settings to the build machine. Environment variables override the file. The scripts read configuration from the repository root, even when called from another directory. Keep deployment-specific values out of Git.

| Variable | Purpose |
| --- | --- |
| `SIGNAGE_ORIGIN` | Required by the Pi tools. Use `http://` or `https://` and a DNS name or IPv4 address, with no path or port. |
| `SIGNAGE_HTTP_PORT` | Published port of the HTTP container. Defaults to 8080. For plain HTTP the Pi uses this port too. |
| `SIGNAGE_CONTENT_DIR` | Host directory for optional static page overrides. Defaults to the empty `./examples` directory. |
| `SIGNAGE_PAGE_1`, `SIGNAGE_PAGE_2` | Paths under the same origin. Defaults are `/screen/1/` and `/screen/2/`. |
| `SIGNAGE_OUTPUT_1`, `SIGNAGE_OUTPUT_2` | X11 output names. Defaults are `HDMI-1` and `HDMI-2`. |
| `SIGNAGE_TIMEZONE` | Time zone of the kiosk OS, default `Etc/UTC`. |
| `SIGNAGE_NTP_SERVER` | Hostname or IPv4 address for [early boot time synchronization](docs/pi-setup.md#clock-synchronization). Defaults to `time.cloudflare.com` on UDP port 123. |
| `SIGNAGE_DEVICES` | Optional, server runtime only. JSON mapping serials to inventory names and screen messages. |
| `SIGNAGE_INVENTORY_TOKEN` | Optional, server runtime only. Secret for reading the device inventory. Leaving it empty disables tracking. |

App Platform terminates TLS for you. With Compose, use a reverse proxy on port 443 for HTTPS and forward the site to the HTTP container. The Pi checks the public certificate chain. Serve the boot files directly, without redirects, compression, authentication or browser challenges. Use plain HTTP only on a trusted network.

## Identify each Pi

The kiosk reads the serial from the Linux device tree, falling back to the `Serial` field in `/proc/cpuinfo`. Both built-in pages show it in the footer. The same Pi might open `/screen/1/?device=0123456789abcdef` and `/screen/2/?device=0123456789abcdef`. This also works for short and custom paths. The kiosk replaces any existing `device` parameter and preserves other parameters and the fragment. Without a valid nonzero 16-digit hexadecimal serial, it opens the shared pages and skips heartbeats.

For existing installations, rebuild the Pi image once and reboot each board. No EEPROM change is needed for this feature. **Serials are public and clients can supply any value.** Keep all display content suitable for public access.

### Set messages for each display

In DigitalOcean, add `SIGNAGE_DEVICES` to **web** with **Run time** scope. Paste just the JSON below as its value, using your own serials. With Compose, put `SIGNAGE_DEVICES=` followed by the JSON on one line in the server's `.env`.

```json
{"0123456789abcdef":{"name":"Lobby","screen1":"Welcome","screen2":"Today at the museum"}}
```

Add one entry per Pi. All three fields are optional. The name appears only in the inventory. The built-in pages render short messages as plain text and keep the standard test card for an unassigned screen. After changing the settings, redeploy the server or run `docker compose up -d`, then reload the pages or reboot the kiosks.

The two virtual displays below used the example serial and messages. The address and port in the screenshot belong to the test network.

![Two 1280 × 720 displays showing Welcome and Today at the museum with the same Pi serial in both footers](docs/device-displays.png)

### Check which boards are online

Generate a separate token with `openssl rand -hex 32` and save it as `SIGNAGE_INVENTORY_TOKEN` in the **web** component's **encrypted, run time only** settings or the server's private `.env`. Keep it off the Pi and separate from the boot signing key. With the token set in your local shell, query your HTTPS origin.

```sh
curl -fsS -H "Authorization: Bearer $SIGNAGE_INVENTORY_TOKEN" \
  https://signage.example.org/api/devices
```

The JSON list includes `device`, `name`, `last_seen` (UTC or `null`) and `online`. Each identified kiosk posts its serial to `/api/heartbeat` every 30 seconds. After 90 seconds without a report the board shows as offline. This indicates recent supervisor activity only. A heartbeat cannot authenticate a board or confirm that either display is working.

The single Go instance keeps the configured devices and up to 1,024 recently seen extra serials in memory. Restarting it clears timestamps and discovered entries, then reloads the configured devices. Without a token, the server ignores heartbeats and `/api/devices` returns 404.

## Publish content with Compose

- To replace a built-in page, put `screen/1/index.html` or `screen/2/index.html` under `SIGNAGE_CONTENT_DIR`. Both URL forms use that override. Removing it restores the Go template. For custom kiosk paths, provide matching files in the same public directory. Keep keys and configuration outside it.
- For one Pi, put its page under `devices/<lowercase-serial>/` in the same directory, for example `devices/0123456789abcdef/screen/1/index.html`. The server tries the device file first, then the shared file, then the built-in page. Custom paths use the same file lookup.
- Put only the generated release files in `./boot/`. The Go server serves them at `/pi5/`. Give the container read access to files and traversal access to directories. Modes 0644 and 0755 work for public content.
- Edit mounted files in place without rebuilding the image or restarting the server. Have each page reload itself or poll for data if changes should appear on an already-open display. Re-run `docker compose up -d` after changing ports or mount paths.
- The Pi build embeds the URLs, display assignments, NTP server and time zone. Rebuild the Pi release after changing them. Changes to the boot host, protocol, port or HTTPS trust root also require an EEPROM update.

## Run the Go server locally

With Go 1.24 or newer, run the following from the repository root. The server uses the standard library, listens on port 8080 and reads local files from `./examples` and `./boot`.

```sh
go test ./...
go run ./web
```

Open [screen 1](http://localhost:8080/screen1) and [screen 2](http://localhost:8080/screen2). The root path opens screen 1 unless you supply `examples/index.html`.

## Pi setup and testing

See [Pi setup and recovery](docs/pi-setup.md) for the temporary SD card, signing, release publication, firmware steps and troubleshooting. No NFS server, TFTP service or custom DHCP options are required.

The [tests](tests/) cover configuration, FAT packaging, signature verification, HTTP delivery and display placement. An ARM64 virtual machine with four Cortex-A76 cores and 4 GiB of RAM downloaded the Docker-built OS from the Go server over HTTP. Chromium loaded both pages on separate 1280 × 720 virtual displays. This test substituted a generic kernel, virtual drivers and test addresses. Separate ARM64 initramfs tests covered HTTP and HTTPS. The Pi 5 EEPROM, GPU and physical HDMI ports still need hardware verification.

```sh
python3 tests/config.py
python3 tests/device.py
tests/clock.sh
python3 tests/release.py
python3 tests/packaging.py
tests/remote.sh
python3 tests/packaging.py --container
```

The packaging tests require Python 3, Bash, dosfstools, mtools, OpenSSL, xxd, curl and `rpi-eeprom-digest`. The Compose test also requires Docker Compose. Run `tests/docker-pi.sh` with Docker and GNU cpio for a full networked Docker build and verification with a temporary signing key. It uses localhost port 19080 by default and downloads several hundred megabytes on a cold build. Run `python3 tests/displays.py` only in an isolated X server with two 1280 × 720 outputs named DUMMY0 and DUMMY1, Chromium, Openbox, xrandr, xset and wmctrl.
