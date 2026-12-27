const mapTemplate = document.querySelector(".flights template");
const mapFrame = mapTemplate.content.querySelector("iframe");

// Select the aircraft already in view so ADSB.lol fetches their tracks.
// noIsolation keeps later arrivals visible. Never block live traffic on history.
async function initialAircraft() {
  if (new URLSearchParams(location.search).get("history") === "0") return [];
  try {
    const response = await fetch("/screen/aircraft.json", {
      signal: AbortSignal.timeout(4000), redirect: "error"
    });
    if (response.ok) {
      const ids = await response.json();
      if (Array.isArray(ids)) return ids.filter(id => typeof id === "string" && /^[0-9a-f]{6}$/.test(id));
    }
  } catch {
    // An unavailable or slow lookup falls back to accumulating live trails.
  }
  return [];
}

let generation = 0;
async function showDenmark() {
  const request = ++generation;
  const ids = await initialAircraft();
  if (request !== generation) return;
  // At zoom 7.2 the country, including Bornholm, fits inside 960 × 768.
  // Each additional zoom level doubles the map's size in pixels.
  const scale = Math.min(innerWidth / 960, innerHeight / 768);
  if (!scale) return;
  const url = new URL(mapFrame.dataset.url);
  url.searchParams.set("zoom", (7.2 + Math.log2(scale)).toFixed(2));
  url.searchParams.set("scale", Math.max(1, Math.min(1.7, scale)).toFixed(2));
  url.searchParams.set("labelScale", "1.25");
  if (ids.length) {
    url.searchParams.set("icao", ids.join(","));
    url.searchParams.set("noIsolation", "1");
  }
  mapFrame.src = url.href;
  if (!mapFrame.isConnected) mapTemplate.replaceWith(mapFrame);
}

function clock() {
  document.querySelector("time").textContent = new Date().toISOString().slice(11, 19) + " UTC";
}

showDenmark();
clock();
setInterval(clock, 1000);

// Chromium can resize several times as the Pi enters fullscreen.
let resizeTimer;
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(showDenmark, 500);
});
window.addEventListener("online", showDenmark);
