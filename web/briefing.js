const select = selector => document.querySelector(selector);
const dateFormat = new Intl.DateTimeFormat("en-GB", {
  weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC"
});

function clock() {
  const now = new Date();
  select("#date").textContent = dateFormat.format(now);
  select("#time").textContent = now.toISOString().slice(11, 19);
}
clock();
setInterval(clock, 1000);

const manual = matchMedia("(max-width: 650px), (prefers-reduced-motion: reduce)");
const viewDuration = 60000; // Both columns travel one viewport height per minute.
const pause = select("#pause");
let paused = false;

// Prefer complete sentences. CSS still limits an unusually long first sentence.
const sentences = Intl.Segmenter && new Intl.Segmenter("en", {granularity: "sentence"});
function fitDescriptions(root) {
  if (!sentences) return;
  for (const p of root.querySelectorAll(".description")) {
    if (p.title) p.textContent = p.title;
    if (p.scrollHeight <= p.clientHeight + 1) continue;
    p.title = p.textContent;
    let excerpt = "";
    for (const {segment} of sentences.segment(p.title)) {
      p.textContent = excerpt + segment;
      if (p.scrollHeight > p.clientHeight + 1) {
        if (excerpt) p.textContent = excerpt.trimEnd();
        break;
      }
      excerpt += segment;
    }
  }
}
window.addEventListener("resize", () => fitDescriptions(document));

// Keep the same story at the top when new entries arrive ahead of it.
function scrollPosition(panel) {
  const list = panel.querySelector("ol");
  const motion = list?.getAnimations()[0];
  if (!motion) return;
  const items = list.querySelectorAll("li:not([aria-hidden])");
  const row = motion.effect.getComputedTiming().progress * items.length;
  return {row, href: items[Math.floor(row)]?.querySelector("a")?.href};
}

function startScroll(panel, position) {
  const list = panel.querySelector("ol");
  if (!list) return;
  fitDescriptions(list);
  const rows = Number(getComputedStyle(list).getPropertyValue("--rows"));
  const items = [...list.children];
  if (manual.matches || items.length <= rows) return;

  // Repeat just the first window so the end of the animation matches its start.
  for (const item of items.slice(0, rows)) {
    const copy = item.cloneNode(true);
    copy.setAttribute("aria-hidden", "true");
    for (const link of copy.querySelectorAll("a")) link.tabIndex = -1;
    list.append(copy);
  }
  list.parentElement.classList.add("scrolling");
  const distance = items.length / rows;
  const motion = list.animate([
    {transform: "translateY(0)"}, {transform: `translateY(-${distance * 100}%)`}
  ], {duration: distance * viewDuration, iterations: Infinity});
  if (position) {
    const index = items.findIndex(item => position.href && item.querySelector("a")?.href === position.href);
    const row = index < 0 ? position.row : index + position.row % 1;
    motion.currentTime = row * viewDuration / rows;
  }
  if (paused) motion.pause();
}

function updateControl() {
  pause.hidden = !select(".scrolling");
  pause.setAttribute("aria-label", paused ? "Resume scrolling" : "Pause scrolling");
  select("#pause path").setAttribute("d", paused ? "M6 4l9 6-9 6z" : "M7 5v10M13 5v10");
}
pause.onclick = () => {
  paused = !paused;
  for (const list of document.querySelectorAll(".scrolling ol")) {
    for (const motion of list.getAnimations()) {
      if (paused) motion.pause();
      else motion.play();
    }
  }
  updateControl();
};

function layout() {
  for (const panel of document.querySelectorAll("main section")) {
    const viewport = panel.querySelector(".viewport");
    if (!viewport) continue;
    viewport.getAnimations({subtree: true}).forEach(motion => motion.cancel());
    viewport.querySelectorAll("li[aria-hidden]").forEach(copy => copy.remove());
    viewport.classList.remove("scrolling");
    viewport.scrollTop = 0;
    startScroll(panel);
  }
  updateControl();
}
manual.addEventListener("change", layout);

function feedStatus(offline = false) {
  const panels = [...document.querySelectorAll("section")];
  const active = panels.reduce((sum, panel) => sum + Number(panel.dataset.online), 0);
  const total = panels.reduce((sum, panel) => sum + Number(panel.dataset.total), 0);
  const label = select("#status");
  label.classList.toggle("warn", offline || active < total);
  label.textContent = offline ? "Reconnecting" : select("[data-loading]") ? "Connecting" :
    active === total ? active + " feeds online" : active + " of " + total + " online";
  const updated = Math.max(...panels.map(panel => Number(panel.dataset.updated)));
  if (updated) select("#updated").textContent = "Last updated " + new Date(updated * 1000).toISOString().slice(11, 16) + " UTC";
  else select("#updated").textContent = select("[data-loading]") ? "Checking sources" : "Waiting for updates";
}

// Keep the previous display if the Droplet is restarting or the network drops.
async function refresh() {
  let retry = 60000;
  try {
    const response = await fetch(location.href, {cache: "no-cache", redirect: "error", signal: AbortSignal.timeout(10000)});
    if (!response.ok) throw new Error();
    const next = new DOMParser().parseFromString(await response.text(), "text/html");
    // Only a new set of embedded assets requires a full page load.
    const version = next.documentElement.dataset.version;
    if (!/^[a-f0-9]{64}$/.test(version)) throw new Error();
    if (version !== document.documentElement.dataset.version) {
      location.reload();
      return;
    }
    const panels = next.querySelectorAll("main section");
    if (panels.length !== document.querySelectorAll("main section").length) throw new Error();
    if (next.querySelector("[data-loading]")) retry = 2500;
    for (const panel of panels) {
      const previous = select("main ." + panel.className);
      if (!previous) continue;
      if (!panel.dataset.updated && previous.dataset.updated) {
        previous.setAttribute("data-stale", "");
        previous.dataset.online = "0";
        previous.toggleAttribute("data-loading", panel.hasAttribute("data-loading"));
      } else if (previous.dataset.updated !== panel.dataset.updated ||
                 previous.dataset.online !== panel.dataset.online ||
                 previous.hasAttribute("data-loading") !== panel.hasAttribute("data-loading") ||
                 previous.hasAttribute("data-stale") !== panel.hasAttribute("data-stale")) {
        const position = scrollPosition(previous);
        previous.replaceWith(panel);
        startScroll(panel, position);
      }
    }
    updateControl();
    feedStatus();
  } catch {
    retry = 15000;
    feedStatus(true);
  }
  setTimeout(refresh, retry);
}
layout();
feedStatus();
setTimeout(refresh, select("[data-loading]") ? 2000 : 60000);
