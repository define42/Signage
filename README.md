# Signage

Boot a Raspberry Pi 4 or 5 Model B over Ethernet and show a different full-screen Chromium page on each HDMI display. One Go HTTP server renders both pages and streams the signed boot files. Each Pi downloads its OS into RAM at startup and can run without an SD card after setup.

| Board | Boot directory | Trusted LAN with HTTP | DigitalOcean or another HTTPS origin |
| --- | --- | --- | --- |
| Raspberry Pi 4 Model B | `/pi4/` | Direct | [LAN relay for the two boot files](docs/pi-setup.md#pi-4-with-an-https-origin), then direct HTTPS |
| Raspberry Pi 5 Model B | `/pi5/` | Direct | Direct HTTPS with the trusted root certificate in EEPROM |

Both use the same screen URLs. Existing Pi 5 installations keep their URLs, key and bootloader settings.

![Two virtual HDMI displays showing the included viewport test cards](docs/displays.png)

| Display | Pi connector | Default path | Short path |
| --- | --- | --- | --- |
| 1 | HDMI 0, nearest USB-C | `/screen/1/` | `/screen1` |
| 2 | HDMI 1 | `/screen/2/` | `/screen2` |

Both paths for each screen return HTML directly. Go renders the hostname, page path, screen number and HDMI label with [one HTML template](web/screen.html) and [shared CSS](web/screen.css). Only the live viewport measurement needs JavaScript. The template and stylesheet are embedded in the binary. Rebuild after editing them, or [mount your own pages](#publish-content-with-compose).

Each browser has its own profile. The supervisor hides the cursor, disables screen blanking, waits for each page independently and restarts a browser if it exits. Profiles reset at reboot. Use pages that work without interactive sign-in.

## Deploy on DigitalOcean App Platform

[The app spec](.do/app.yaml) builds the Dockerfile from `main` and redeploys on push. It runs one paid `apps-s-1vcpu-0.5gb` web instance on port 8080. App Platform routes the whole site to the Go server and checks `/healthz`.

With GitHub access configured in DigitalOcean and `doctl` authenticated, run these commands from the repository root. The second command creates the billable app.

```sh
doctl apps spec validate .do/app.yaml
doctl apps create --spec .do/app.yaml
```

The initial deployment serves both display pages. To build both boot images, follow the [Docker build and signing steps](docs/pi-setup.md#digitalocean-app-platform). On the **web** component, set `SIGNAGE_BUILD_PI=1` and the public HTTPS `SIGNAGE_ORIGIN` at build time. Add `SIGNAGE_BOOT_KEY_B64` as an encrypted runtime-only secret. This mode ignores both prebuilt release URLs. No ARM runner or manual release upload is needed.

The Go service signs each model's `boot.img` separately and serves the matching `boot.sig` under that model's directory. Both paths serve one shared, versioned OS file containing both sets of kernel modules. [Provision the bootloader](docs/pi-setup.md) once on each board using the same public key.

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

Use literal, unquoted `NAME=value` lines in `.env`. Copy the shared settings to the Pi build machine. Environment variables override the file. The scripts read configuration from the repository root, even when called from another directory. Keep deployment-specific values out of Git.

| Variable | Purpose |
| --- | --- |
| `SIGNAGE_ORIGIN` | Required by the Pi tools. Use `http://` or `https://` and a DNS name or IPv4 address, with no path or port. |
| `SIGNAGE_HTTP_PORT` | Published port of the HTTP container. Defaults to 8080. For plain HTTP the Pi uses this port too. |
| `SIGNAGE_CONTENT_DIR` | Host directory for optional static page overrides. Defaults to the empty `./examples` directory. |
| `SIGNAGE_PAGE_1`, `SIGNAGE_PAGE_2` | Paths under the same origin. Defaults are `/screen/1/` and `/screen/2/`. |
| `SIGNAGE_OUTPUT_1`, `SIGNAGE_OUTPUT_2` | X11 output names. Defaults are `HDMI-1` and `HDMI-2`. |
| `SIGNAGE_TIMEZONE` | Time zone of the kiosk OS, default `Etc/UTC`. |
| `SIGNAGE_NTP_SERVER` | Hostname or IPv4 address for [early boot time synchronization](docs/pi-setup.md#clock-synchronization). Defaults to `time.cloudflare.com` on UDP port 123. |
| `SIGNAGE_PI_MODEL` | Optional `4` or `5` for off-board release checks. Defaults to the detected model or `5` off-board. The Docker build always builds both when enabled. |
| `SIGNAGE_PI4_BOOT_HOST` | On a Pi 4 with an HTTPS origin, the LAN relay hostname or IPv4 address. The bootloader uses HTTP on `SIGNAGE_HTTP_PORT`. |
| `SIGNAGE_PI4_RELAY_ORIGIN` | LAN relay container only. Setting the upstream HTTPS origin switches this instance to serving only Pi 4 boot files and `/healthz`. |

App Platform terminates TLS for you. With Compose, use a reverse proxy on port 443 for HTTPS and forward the site to the HTTP container. The Pi checks the public certificate chain. Serve the boot files directly, without redirects, compression, authentication or browser challenges. Use plain HTTP only on a trusted network.

### Publish content with Compose

- To replace a built-in page, put `screen/1/index.html` or `screen/2/index.html` under `SIGNAGE_CONTENT_DIR`. Both URL forms use that override. Removing it restores the Go template. For custom kiosk paths, provide matching files in the same public directory. Keep keys and configuration outside it.
- Put the three Pi 5 release files in `./boot/` and the Pi 4 release files in `./boot/pi4/`. The Go server serves them at `/pi5/` and `/pi4/` respectively. Give the container read access to files and traversal access to directories. Modes 0644 and 0755 work for public content.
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

The [tests](tests/) cover configuration, FAT packaging, signature verification, HTTP delivery and display placement. ARM64 emulation tests used Cortex-A72 and Cortex-A76 CPU models, a generic kernel, virtual drivers and test addresses. Chromium loaded both pages on separate 1280 × 720 virtual displays. The Cortex-A72 test downloaded the shared Docker-built OS through the Pi 4 path. Separate ARM64 initramfs tests covered HTTP and HTTPS. Bootloader, GPU and physical HDMI operation still need hardware verification on both boards.

```sh
python3 tests/config.py
tests/clock.sh
python3 tests/release.py
python3 tests/packaging.py
tests/remote.sh
python3 tests/packaging.py --container
```

The packaging tests require Python 3, Bash, dosfstools, mtools, OpenSSL, xxd, curl and `rpi-eeprom-digest`. The Compose test also requires Docker Compose. Run `tests/docker-pi.sh` with Docker and GNU cpio for a full networked build. It checks both FAT images, initramfs contents, signatures and the single shared OS. It uses localhost port 19080 by default and downloads several hundred megabytes on a cold build. Run `python3 tests/displays.py` only in an isolated X server with two 1280 × 720 outputs named DUMMY0 and DUMMY1, Chromium, Openbox, xrandr, xset and wmctrl.
