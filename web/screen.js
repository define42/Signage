const map = document.querySelector("#map");
const aircraft = document.querySelector("#aircraft");
const template = document.querySelector("template").content.firstElementChild;
const statusLabel = document.querySelector("#status");
let planes = [];
let updated;

// Use the same Web Mercator coordinates for the tiles and both marker layers.
function project(lat, lon, size) {
  const y = Math.asinh(Math.tan(lat * Math.PI / 180));
  return [(lon + 180) / 360 * size, (1 - y / Math.PI) / 2 * size];
}

function view() {
  // Fit Denmark including Bornholm and leave room beneath southern aircraft.
  const scale = Math.min(innerWidth / 960, innerHeight / 768);
  const size = 256 * 2 ** 7 * scale;
  const [x, y] = project(56.15, 11.4, size);
  return {size, left: x - innerWidth / 2, top: y - innerHeight / 2 + 20 * scale};
}

function drawMap() {
  const {size, left, top} = view();
  if (!size) return;
  positionVessels(size, left, top);
  const zoom = Math.round(Math.log2(size / 256));
  const tile = size / 2 ** zoom;
  map.replaceChildren();
  for (let x = Math.floor(left / tile); x * tile < left + innerWidth; x++) {
    for (let y = Math.floor(top / tile); y * tile < top + innerHeight; y++) {
      const img = new Image();
      img.src = `https://tile.openstreetmap.org/${zoom}/${x}/${y}.png`;
      img.style.left = Math.round(x * tile - left) + "px";
      img.style.top = Math.round(y * tile - top) + "px";
      img.width = img.height = Math.ceil(tile);
      map.append(img);
    }
  }
}

const roles = new Map(Array.from(document.querySelectorAll(".legend [data-role]"),
  item => [item.dataset.role, item.textContent]));
const routes = new Map();
let markers = [];

function drawAircraft() {
  const {size, left, top} = view();
  markers = [];
  aircraft.replaceChildren();
  for (const plane of planes) {
    const [px, py] = project(plane.lat, plane.lon, size);
    const x = Math.round(px - left), y = Math.round(py - top);
    if (x < 0 || y < 0 || x >= innerWidth || y >= innerHeight) continue;
    const node = template.cloneNode(true);
    node.style.left = x + "px";
    node.style.top = y + "px";
    const icon = node.querySelector("svg");
    icon.dataset.role = roles.has(plane.role) ? plane.role : "unknown";
    icon.setAttribute("aria-label", roles.get(icon.dataset.role));
    // Only the SVG uses this scale. Its em-based offsets keep it centred.
    icon.style.fontSize = `max(5px, ${plane.iconScale ?? 1}em)`;
    icon.style.transform = `rotate(${plane.track ?? 0}deg)`;
    node.querySelector("strong").textContent = plane.flight || plane.hex.toUpperCase();
    const route = node.querySelector(".route");
    route.textContent = routes.get(plane.flight) || "";
    const speed = plane.speed ?? "—";
    node.querySelector("small").textContent = `${plane.altitude} m · ${speed} km/t`;
    aircraft.append(node);
    markers.push({x, y, icon, label: node.querySelector(".label"), route, flight: plane.flight});
  }
  placeLabels();
  loadRoutes();
}

// Keep all the details together below the aircraft, clear of other markers.
function placeLabels() {
  if (!markers.length) return;
  for (const {label} of markers) label.hidden = false;
  const occupied = ["header", ".legend", "footer"].map(s => document.querySelector(s).getBoundingClientRect());
  const shipBounds = vessels.getBoundingClientRect();
  // Measure before moving any labels to avoid repeated layout on the Pi.
  const sizes = markers.map(({x, y, icon, label}) => {
    const gap = icon.clientWidth / 2;
    occupied.push({left: x - gap, right: x + gap, top: y - gap, bottom: y + gap});
    const {width, height} = label.getBoundingClientRect();
    return {width, height, gap};
  });
  markers.forEach(({x, y, label}, i) => {
    const {width, height, gap} = sizes[i];
    const top = y + gap, bottom = top + height;
    // Prefer the centred box on ties. In ports, cover as little ship traffic
    // as possible while keeping each box under its own aircraft.
    let best;
    let leastCovered = Infinity;
    for (const fraction of [.5, .25, .75, .1, .9]) {
      const left = Math.max(0, Math.min(x - width * fraction, innerWidth - width));
      const right = left + width;
      if (right > innerWidth || bottom > innerHeight) continue;
      if (occupied.some(b => left < b.right && right > b.left &&
          top < b.bottom && bottom > b.top)) continue;
      const covered = shipOverlap(shipBounds, left, top, right, bottom);
      if (covered < leastCovered) {
        best = {left, top, right, bottom};
        leastCovered = covered;
      }
      if (!covered) break;
    }
    if (best) {
      label.style.left = (best.left - x) + "px";
      label.style.top = gap + "px";
      occupied.push(best);
    } else {
      label.hidden = true;
    }
  });
}

// Keep one lookup in flight, even if the screen resizes during a request.
// Unknown routes don't prevent us from displaying the flight measurements.
let loadingRoutes = false;
async function loadRoutes() {
  if (loadingRoutes) return;
  loadingRoutes = true;
  try {
    while (true) {
      const next = markers.find(m => !m.label.hidden && /^[A-Z0-9]{3,8}$/.test(m.flight)
        && !routes.has(m.flight));
      if (!next) return;
      const flight = next.flight;
      const response = await fetch("https://api.adsbdb.com/v0/callsign/" + flight, {
        signal: AbortSignal.timeout(4000), redirect: "error"
      });
      if (response.status === 404) {
        routes.set(flight, "");
        continue;
      }
      if (!response.ok) return;
      const {origin, destination} = (await response.json()).response.flightroute;
      const from = origin.iata_code || origin.icao_code;
      const to = destination.iata_code || destination.icao_code;
      const text = from && to ? `${from} → ${to}` : "";
      routes.set(flight, text);
      for (const marker of markers) {
        if (marker.flight === flight) marker.route.textContent = text;
      }
    }
  } catch {
    // Retry on the next position check.
  } finally {
    loadingRoutes = false;
  }
}

async function updateAircraft() {
  try {
    const response = await fetch("/screen/aircraft.json", {
      signal: AbortSignal.timeout(8000), redirect: "error"
    });
    if (!response.ok) throw new Error();
    const timestamp = response.headers.get("Last-Modified");
    const incoming = await response.json();
    statusLabel.textContent = "Flights " + new Date(timestamp).toISOString().slice(11, 16);
    if (timestamp !== updated) {
      planes = incoming;
      updated = timestamp;
      const current = new Set(planes.map(p => p.flight));
      for (const flight of routes.keys()) {
        if (!current.has(flight)) routes.delete(flight);
      }
      drawAircraft();
    } else {
      // Give aircraft competing for the same space a turn on the next check.
      if (markers.some(m => m.label.hidden)) {
        markers.sort((a, b) => Number(b.label.hidden) - Number(a.label.hidden));
        placeLabels();
      }
      loadRoutes();
    }
  } catch {
    statusLabel.textContent = updated ? "Flights cached " + new Date(updated).toISOString().slice(11, 16) : "Flights offline";
  }
}

const vessels = document.querySelector("#vessels");
const vesselStatus = document.querySelector("#vessel-status");
let lastVesselUpdate = 0;
let loadingVessels = false;
let shipMask;

// Sample a small copy of the transparent overlay once per AIS update.
// The same mask works at every display resolution, including 4K.
function shipOverlap(bounds, left, top, right, bottom) {
  if (!shipMask || !bounds.width) return 0;
  const {width, height, data} = shipMask;
  const scale = width / bounds.width;
  const x0 = Math.max(0, Math.floor((left - bounds.left) * scale));
  const y0 = Math.max(0, Math.floor((top - bounds.top) * scale));
  const x1 = Math.min(width, Math.ceil((right - bounds.left) * scale));
  const y1 = Math.min(height, Math.ceil((bottom - bounds.top) * scale));
  let covered = 0;
  for (let y = y0; y < y1; y++) {
    for (let x = x0; x < x1; x++) covered += data[4 * (y * width + x) + 3];
  }
  return covered;
}

function positionVessels(size, left, top) {
  // The overlay spans six columns of zoom-7 tiles, starting at tile (65, 38).
  const tile = size / 2 ** 7;
  vessels.style.left = (65 * tile - left) + "px";
  vessels.style.top = (38 * tile - top) + "px";
  vessels.style.width = (6 * tile) + "px";
}

async function updateVessels() {
  if (loadingVessels) return;
  loadingVessels = true;
  let url;
  try {
    const response = await fetch("/screen/vessels.svg", {
      signal: AbortSignal.timeout(10000), redirect: "error", cache: "no-store"
    });
    if (!response.ok) throw new Error();
    // Decode off-screen so the previous picture stays visible during refresh.
    url = URL.createObjectURL(await response.blob());
    const image = new Image();
    image.alt = "";
    image.src = url;
    await image.decode();
    vessels.replaceChildren(image);
    const context = new OffscreenCanvas(384, 256).getContext("2d");
    context.drawImage(image, 0, 0, 384, 256);
    shipMask = context.getImageData(0, 0, 384, 256);
    placeLabels();
    loadRoutes();
    lastVesselUpdate = Date.parse(response.headers.get("Last-Modified")) || Date.now();
    vesselStatus.textContent = "Ships " + new Date(lastVesselUpdate).toISOString().slice(11, 16);
  } catch {
    if (Date.now() - lastVesselUpdate > 300000) {
      vessels.replaceChildren();
      shipMask = null;
    }
    vesselStatus.textContent = vessels.firstChild ? "Ships cached" : "Ships offline";
  } finally {
    if (url) URL.revokeObjectURL(url);
    loadingVessels = false;
  }
}

function updateTraffic() {
  updateAircraft();
  updateVessels();
}

function clock() {
  document.querySelector("time").textContent = new Date().toISOString().slice(11, 19) + " UTC";
}

drawMap();
updateTraffic();
clock();
setInterval(clock, 1000);
setInterval(updateTraffic, 30000);

// Chromium can resize several times as the Pi enters fullscreen.
let resizeTimer;
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(() => {
    drawMap();
    drawAircraft();
  }, 500);
});
window.addEventListener("online", () => {
  drawMap();
  updateTraffic();
});
