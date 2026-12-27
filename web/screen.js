const mapTemplate = document.querySelector(".flights template");
const mapFrame = mapTemplate.content.querySelector("iframe");

function showDenmark() {
  // At zoom 7.2 the country, including Bornholm, fits inside 960 × 768.
  // Each additional zoom level doubles the map's size in pixels.
  const scale = Math.min(innerWidth / 960, innerHeight / 768);
  if (!scale) return;
  const url = new URL(mapFrame.dataset.url);
  url.searchParams.set("zoom", (7.2 + Math.log2(scale)).toFixed(2));
  url.searchParams.set("scale", Math.max(1, Math.min(1.7, scale)).toFixed(2));
  url.searchParams.set("labelScale", "1.25");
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
