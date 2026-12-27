# Signage

Boot a Raspberry Pi 4 or 5 Model B over Ethernet and show a different full-screen Chromium page on each HDMI display. One Go server renders both pages and streams the signed boot files. Each Pi downloads its OS into RAM at startup and can run without an SD card after setup.

[Deploy on a DigitalOcean Droplet](docs/droplet.md) to boot both models directly from the same hostname.

| Board | First two files | OS and both displays |
| --- | --- | --- |
| Raspberry Pi 4 Model B | Signed `/pi4/boot.img` and `/pi4/boot.sig` over HTTP on port 80 | HTTPS on port 443 |
| Raspberry Pi 5 Model B | Signed `/pi5/boot.img` and `/pi5/boot.sig` over HTTPS on port 443 | HTTPS on port 443 |

| Display | Pi connector | Default path | Short path |
| --- | --- | --- | --- |
| 1 · Portrait CVEs | HDMI 0, nearest USB-C | `/screen/1/` | `/screen1` |
| 2 · Flights and ships around Denmark | HDMI 1 | `/screen/2/` | `/screen2` |

Both paths for each screen return HTML directly. The Go binary embeds both pages, so rebuild the server after editing their source or [mount your own pages](#publish-content-with-compose).

Each browser has its own profile. The supervisor hides the cursor, disables screen blanking, waits for each page independently and restarts a browser if it exits. Profiles reset at reboot. Use pages that work without interactive sign-in.

## Built-in displays

<a href="docs/security-briefing.png"><img src="docs/security-briefing.png" height="360" alt="Screen 1 showing 24 CVEs in portrait, grouped by severity"></a>
<a href="docs/flights-denmark.png"><img src="docs/flights-denmark.png" height="360" alt="Screen 2 showing aircraft, ships, temperatures and rain radar on a map of Denmark"></a>

**Screen 1** shows the 24 newest distinct High and Critical vulnerabilities from [CVE Feed](https://cvefeed.io/rssfeed/severity/high.xml) together, without scrolling. Critical entries come first, newest first within each severity. The counts reflect the entries on screen. Each row shows the CVE ID, severity, CVSS score, linked title and publication time in UTC. Titles can take up to three lines. Open the title for the full description.

Turn the first monitor **90° clockwise**, with its original top edge on the right. Leave the Pi's HDMI output in landscape. The page compensates for the physical turn and scales to fit. If the browser already reports a portrait viewport, the page stays upright. On a regular desktop, use [the upright preview](http://localhost:8080/screen/1/?mount=none).

The Go server fetches CVEs from `cvefeed.io` over HTTPS every 10 minutes while Screen 1 is open. Kiosks share the last successful results in memory. **Cached** means the latest fetch failed and those results are still on screen.

**Screen 2** shows aircraft, ships, temperatures and rain radar on one full-screen landscape map of Denmark, including Bornholm. The feeds update independently, so an outage in one leaves the others running.

**Aircraft** point in the direction of travel. Larger aircraft have larger icons. The map uses the greater of length and wingspan for each model in the [FAA Aircraft Characteristics Database](https://www.faa.gov/airports/engineering/aircraft_char_database). It compresses the size differences for readability. If the model is missing, the map uses the ADS-B category or a standard icon size. One box beneath each aircraft shows its callsign and departure and arrival airport codes, with altitude in metres and ground speed in km/t in smaller text. A dash means the route or speed is unknown. In crowded areas, aircraft take turns showing their labels every 30 seconds. Labels that would cover an aircraft stay hidden.

The aircraft legend shows estimated roles. **Yellow** indicates passenger, **orange** cargo, **red** military, **purple** private or business, **green** helicopter and **white** unknown. The military database flag and known military models take priority, followed by rotorcraft identification. The server estimates other roles from aircraft models and callsign prefixes. An operator can carry both passengers and freight, so colors cannot confirm what is on board.

The UTC clock runs continuously. **Flights** and **Ships** show the UTC times of their last successful lookups. The server fetches an aircraft snapshot about every three minutes while the map is open. Kiosks share the result to stay within the [ADSB.lol keyless limit](https://www.adsb.lol/docs/open-data/free-adsb-api). **Flights cached** means the screen is showing the previous aircraft positions after a failed lookup. Routes are matched by callsign and can be out of date.

**Ships** appear without text labels. Arrows point along the reported heading, falling back to course over ground. A dot means neither is available. Marker size increases with the square root of the reported length so small boats remain visible. Missing lengths use the sum of the distances from the antenna to the bow and stern when available, otherwise a 25 m reference size.

Ships and aircraft share **yellow** for passengers and **orange** for cargo. Pleasure craft share **purple** with private and business aircraft. The ship legend also uses **turquoise** for tankers, **blue** for fishing vessels and **white** for other or unknown AIS types.

The server checks [Open Waters AIS](https://openwaters.io/ais/) every 30 seconds while the map is open. It draws reports from the last five minutes and sends only the marker image to browsers. **Ships cached** means the latest lookup failed and the previous image remains visible for up to five minutes. **Ships offline** means there is no recent image to show. Coverage varies by receiver and source. This display is for information only and is unsuitable for navigation.

**Temperatures** appear in °C at up to 20 Danish stations. Amber thermometers show [air temperature](https://www.dmi.dk/friedata/dokumentation/meteorological-observations-data) two metres above ground. Blue waves show [water temperature](https://www.dmi.dk/friedata/dokumentation/oceanographic-observations-data) a few metres below the surface inside a harbour. The dot marks the station. In busy areas the map hides readings to keep traffic visible.

The server checks [DMI Open Data](https://www.dmi.dk/friedata/dokumentation/terms-of-use) every ten minutes while the map is open. The legend shows the latest observation time in UTC for each type. Readings expire after 45 minutes. The map selects stations and rounds their observations to one decimal place under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

**Rain radar** uses the lowest full-range sweep from each of [DMI's five weather radars](https://www.dmi.dk/friedata/dokumentation/radar-data) at Rømø, Sindal, Samsø, Stevns and Bornholm. Where coverage overlaps, the nearest station with a valid reading takes priority, including when it reports dry conditions. This reduces rings caused by echoes high above the ground. Even the lowest beam rises with distance, so precipitation shown on the map may evaporate before reaching the surface.

Pale blue indicates light precipitation. Deeper blue and purple indicate heavier precipitation. Diagonal lines mark areas without coverage. DMI takes a full-range scan every ten minutes. Publication can take another 13 minutes, so the legend shows the scan time in UTC. **Partial** means fewer than five stations reported for that scan. The server retries missing stations every minute without mixing scan times. **Cached** marks the last available image during an outage. The map removes scans older than 30 minutes.

Use the **Opacity** slider in the lower-left legend. It starts at 55%. Set it to 0% to hide the radar and stop requests, or 100% for full color. The browser remembers changes when local storage is available. To set the starting value on a Pi after every reboot, use a URL preset such as `SIGNAGE_PAGE_2=/screen/2/?radar=35` when building the Pi image. A preset takes precedence over the stored value on page load.

The Go server downloads the station volume files from the [DMI radar API](https://www.dmi.dk/friedata/dokumentation/radar-data-api). It reads the horizontal reflectivity (DBZH) at about 0.5° elevation, estimates rain rates using the Marshall–Palmer relation and projects the measurements onto the Web Mercator map. All kiosks share one cached PNG with transparent dry areas, adapted under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The server decodes one HDF5 file at a time in a writable temporary directory. Both Compose configurations provide a 16 MiB memory-backed `/tmp` and keep the root filesystem read-only.

Allow outbound HTTPS from the server to `api.adsb.lol`, `ais.openwaters.io` and `opendataapi.dmi.dk` and from the Pi to `api.adsbdb.com` and `tile.openstreetmap.org`. Personal use works without a key. Business displays need [Open Waters commercial access](https://openwaters.io/ais/pricing/) through a plan with area coverage or a qualifying receiver contribution.

Flight data by [ADSB.lol](https://adsb.lol/), routes by [ADSBDB](https://www.adsbdb.com/) and map data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright). ADSB.lol and OpenStreetMap data use the [Open Database License](https://opendatacommons.org/licenses/odbl/1-0/).

The map uses data from [AISHub contributors](https://www.aishub.net/). It also contains information from the [Open Waters AIS volunteer database](https://openwaters.io/ais/), available under the [ODbL](https://opendatacommons.org/licenses/odbl/1-0/). See [source credits and licenses](https://openwaters.io/ais/faq/license/) for individual feeds.

## Automatic display updates

Both built-in pages check the server once a minute. Changes to a page's embedded HTML, CSS or JavaScript trigger a reload of that screen. Screen 1 updates CVEs in place. Screen 2 keeps the map running during routine checks. Changing the mount setting reloads only Screen 1. If an update check fails during a deployment or network outage, the current page stays visible and the browser retries.

After deploying this updater for the first time, restart the Pi once so both browsers load it. Later web changes only need a server rebuild and deployment. The updater does not deploy Git changes, install OS updates or modify the EEPROM. Pi OS changes take effect on the next boot. Custom pages mounted over the built-in pages must provide their own refresh logic.

## Deploy on a DigitalOcean Droplet

The [Droplet Compose file](compose.droplet.yaml) builds both ARM64 boot images and a single shared Debian system. A single Go container signs both images with one mounted key and uses [CertMagic](https://github.com/caddyserver/certmagic) to obtain and renew a Let's Encrypt certificate.

- **HTTP** on public port 80 maps to port 8080. Go accepts `GET` and `HEAD` for `/pi4/boot.img` and `/pi4/boot.sig` and handles ACME HTTP-01 challenges. All other application requests receive a 308 redirect to the configured HTTPS origin.
- **HTTPS** on public port 443 maps to port 8443. Go serves all routes, including both OS downloads, the Pi 5 boot files, both screens and `/healthz`.

Follow the [Droplet setup and migration guide](docs/droplet.md) to configure the hostname, install the signing key and start the server. Use [the Droplet environment template](deploy/droplet.env.example) on the server and the temporary Pi setup card. Complete [Pi setup](docs/pi-setup.md) for each board.

## Start the HTTP server with Docker Compose

Use this separate setup for local testing, serving prebuilt releases or running a LAN relay. For the public server use the [Droplet guide](docs/droplet.md).

On a host with Docker and Docker Compose v2, clone the repository and create your local configuration.

```sh
git clone --branch main https://github.com/define42/Signage.git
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
| `SIGNAGE_ACME_EMAIL` | Optional contact email for the Let's Encrypt account. |
| `SIGNAGE_HTTP_PORT` | Optional HTTP port for Pi firmware. Defaults to 80 for a Pi 4 using the HTTPS origin’s hostname and 8080 for a LAN server or relay. |
| `SIGNAGE_CONTENT_DIR` | Host directory for optional static page overrides. Defaults to the empty `./examples` directory. |
| `SIGNAGE_SCREEN_1_MOUNT` | Physical rotation of Screen 1. Use `clockwise` (default), `counterclockwise` or `none`. This setting applies only to the web server. |
| `SIGNAGE_OPENWATERS_TOKEN` | Optional Open Waters AIS token for Screen 2. Set only on the server and keep it off Pi setup cards. |
| `SIGNAGE_PAGE_1`, `SIGNAGE_PAGE_2` | Paths under the same origin. Defaults are `/screen/1/` and `/screen/2/`. |
| `SIGNAGE_OUTPUT_1`, `SIGNAGE_OUTPUT_2` | X11 output names. Defaults are `HDMI-1` and `HDMI-2`. |
| `SIGNAGE_TIMEZONE` | Time zone of the kiosk OS, default `Etc/UTC`. |
| `SIGNAGE_NTP_SERVER` | Hostname or IPv4 address for [early boot time synchronization](docs/pi-setup.md#clock-synchronization). Defaults to `time.cloudflare.com` on UDP port 123. |
| `SIGNAGE_PI_MODEL` | Optional `4` or `5` for off-board release checks. Defaults to the detected model or `5` off-board. The Docker build always builds both when enabled. |
| `SIGNAGE_PI4_BOOT_HOST` | Optional hostname or IPv4 address for a separate Pi 4 LAN relay. Leave unset to use the host from `SIGNAGE_ORIGIN`. |
| `SIGNAGE_PI4_RELAY_ORIGIN` | LAN relay container only. Setting the upstream HTTPS origin switches this instance to serving only Pi 4 boot files and `/healthz`. |

The Droplet passes `SIGNAGE_ORIGIN` to the Go process at runtime to enable CertMagic. This requires an HTTPS origin with a public DNS name. The local Compose file leaves it unset in the container and serves plain HTTP on a trusted network. Keep boot files free of redirects, compression, authentication and browser challenges.

### Publish content with Compose

- To replace a built-in page, put `screen/1/index.html` or `screen/2/index.html` under `SIGNAGE_CONTENT_DIR`. Both URL forms use that override. Removing it restores the Go template. For custom kiosk paths, provide matching files in the same public directory. Keep keys and configuration outside it.
- For local Compose only, put the three Pi 5 release files in `./boot/` and the Pi 4 release files in `./boot/pi4/`. The Go server serves them at `/pi5/` and `/pi4/` respectively. Give the container read access to files and traversal access to directories. Modes 0644 and 0755 work for public content.
- Edit mounted files in place without rebuilding the image or restarting the server. Have each page reload itself or poll for data if changes should appear on an already-open display. Re-run `docker compose up -d` after changing ports or mount paths.
- The Pi build embeds the URLs, display assignments, NTP server and time zone. Rebuild the Pi release after changing them. Changes to the boot host, protocol, port or HTTPS trust root also require an EEPROM update.

## Run the Go server locally

With Go 1.26 or newer, run the following from the repository root with `SIGNAGE_ORIGIN` unset in your shell. The server listens on HTTP port 8080 and reads local files from `./examples` and `./boot`.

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

The packaging tests require Python 3, Bash, dosfstools, mtools, OpenSSL, xxd, curl and `rpi-eeprom-digest`. The Compose test also requires Docker Compose. Run `tests/docker-pi.sh` with Docker and GNU cpio for a full networked build. It checks both FAT images, initramfs contents, signatures and the single shared OS. It uses localhost port 19080 by default and downloads several hundred megabytes on a cold build. Run `tests/droplet.sh` with Docker Compose v2.24.4 or newer to test the public routes on loopback. It uses temporary signing keys and a local [Pebble](https://github.com/letsencrypt/pebble) ACME server to check issuance and certificate reuse after container replacement. Run `python3 tests/displays.py` only in an isolated X server with two 1280 × 720 outputs named DUMMY0 and DUMMY1, Chromium, Openbox, xrandr, xset and wmctrl.
