const map = document.querySelector("#map");
const aircraft = document.querySelector("#aircraft");
const template = document.querySelector("template").content.firstElementChild;
const statusLabel = document.querySelector("#status");
let planes = [];
let updated;

// Use the same Web Mercator coordinates for the tiles and the aircraft.
function project(lat, lon, size) {
  const y = Math.asinh(Math.tan(lat * Math.PI / 180));
  return [(lon + 180) / 360 * size, (1 - y / Math.PI) / 2 * size];
}

function view() {
  // Fit Denmark including Bornholm and leave room beneath southern aircraft.
  const scale = Math.min(innerWidth / 960, innerHeight / 768);
  const size = 256 * 2 ** 7.1 * scale;
  const [x, y] = project(56.15, 11.4, size);
  return {size, left: x - innerWidth / 2, top: y - innerHeight / 2};
}

function drawMap() {
  const {size, left, top} = view();
  if (!size) return;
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
    node.querySelector("svg").style.transform = `rotate(${plane.track ?? 0}deg)`;
    node.querySelector("strong").textContent = plane.flight || plane.hex.toUpperCase();
    const route = node.querySelector(".route");
    route.textContent = routes.get(plane.flight) || "";
    const speed = plane.speed ?? "—";
    const metrics = node.querySelector("small");
    metrics.textContent = `${plane.altitude} m · ${speed} km/t`;
    aircraft.append(node);
    markers.push({x, y, metrics, label: node.querySelector(".label"), route, flight: plane.flight});
  }
  placeLabels();
  loadRoutes();
}

// Reserve space below the aircraft for measurements before placing routes.
function placeLabels() {
  if (!markers.length) return;
  const occupied = ["header", "footer"].map(s => document.querySelector(s).getBoundingClientRect());
  const gap = aircraft.querySelector("svg").clientWidth / 2;
  for (const {x, y} of markers) {
    occupied.push({left: x - gap, right: x + gap, top: y - gap, bottom: y + gap});
  }

  function place({x, y}, element, {width, height}, positions) {
    for (const [dx, dy] of positions) {
      const left = x + dx, top = y + dy, right = left + width, bottom = top + height;
      if (left < 0 || top < 0 || right > innerWidth || bottom > innerHeight) continue;
      if (occupied.some(b => left < b.right && right > b.left &&
          top < b.bottom && bottom > b.top)) continue;
      element.style.left = dx + "px";
      element.style.top = dy + "px";
      occupied.push({left, top, right, bottom});
      return;
    }
    element.hidden = true;
  }

  // Measure before moving any labels to avoid repeated layout on the Pi.
  const sizes = markers.map(m => ({
    metrics: m.metrics.getBoundingClientRect(),
    label: m.label.getBoundingClientRect()
  }));
  markers.forEach((m, i) => {
    const rect = sizes[i].metrics;
    // Keep the plane above its measurements even if a neighbour blocks the centre.
    const positions = [];
    for (const dy of [gap, gap + rect.height + 2]) {
      for (const fraction of [.5, .25, .75, .1, .9]) {
        const left = Math.max(0, Math.min(m.x - rect.width * fraction, innerWidth - rect.width));
        positions.push([left - m.x, dy]);
      }
    }
    place(m, m.metrics, rect, positions);
  });
  markers.forEach((m, i) => {
    const rect = sizes[i].label;
    const {width, height} = rect;
    place(m, m.label, rect, [
      [gap, gap - height - 2], [-gap - width, gap - height - 2],
      [gap, -height], [-gap - width, -height]
    ]);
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
    statusLabel.textContent = "Positions " + new Date(timestamp).toISOString().slice(11, 16);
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
      if (markers.some(m => m.metrics.hidden)) {
        markers.sort((a, b) => Number(b.metrics.hidden) - Number(a.metrics.hidden));
        for (const {metrics, label} of markers) {
          metrics.hidden = label.hidden = false;
        }
        placeLabels();
      }
      loadRoutes();
    }
  } catch {
    statusLabel.textContent = updated ? "Cached " + new Date(updated).toISOString().slice(11, 16) : "Reconnecting";
  }
}

function clock() {
  document.querySelector("time").textContent = new Date().toISOString().slice(11, 19) + " UTC";
}

drawMap();
updateAircraft();
clock();
setInterval(clock, 1000);
setInterval(updateAircraft, 30000);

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
  updateAircraft();
});
