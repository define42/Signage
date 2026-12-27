const select = selector => document.querySelector(selector);
const root = document.documentElement;
const manual = matchMedia("(max-width: 650px), (prefers-reduced-motion: reduce)");
const dateFormat = new Intl.DateTimeFormat("en-GB", {
  weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC"
});
const viewDuration = 60000; // One incident list viewport per minute.
let board = select("main");
let edition = board.outerHTML;
let paused = false;

function clock() {
  const now = new Date();
  select("#date").textContent = dateFormat.format(now);
  select("#time").textContent = now.toISOString().slice(11, 19);
}

function fitCVEs() {
  const list = select(".cves ol");
  if (!list) return;
  list.classList.remove("compact");
  if (list.scrollHeight > list.clientHeight + 1) list.classList.add("compact");
}

// If a new headline arrives ahead of the visible ones, keep the same story
// at the top and preserve the fraction of it that has already scrolled by.
function scrollPosition() {
  const list = select(".scrolling ol");
  const motion = list?.getAnimations()[0];
  if (!motion) return;
  const items = list.querySelectorAll("li:not([aria-hidden])");
  const row = motion.effect.getComputedTiming().progress * items.length;
  return {row, href: items[Math.floor(row)]?.querySelector("a")?.href};
}

function updateControl() {
  const pause = select("#pause");
  pause.hidden = !select(".scrolling");
  pause.setAttribute("aria-label", paused ? "Resume scrolling" : "Pause scrolling");
  select("#pause path").setAttribute("d", paused ? "M6 4l9 6-9 6z" : "M7 5v10M13 5v10");
}

function layoutNews(position) {
  clock();
  const list = select(".news ol");
  if (!list) return;
  const viewport = list.parentElement;
  list.getAnimations().forEach(motion => motion.cancel());
  list.querySelectorAll("li[aria-hidden]").forEach(copy => copy.remove());
  viewport.classList.remove("scrolling");
  viewport.scrollTop = 0;

  const rows = Number(getComputedStyle(list).getPropertyValue("--rows"));
  const items = [...list.children];
  if (manual.matches || items.length <= rows) {
    updateControl();
    return;
  }
  // Repeat only the first window so the loop joins without a blank frame.
  for (const item of items.slice(0, rows)) {
    const copy = item.cloneNode(true);
    copy.setAttribute("aria-hidden", "true");
    for (const link of copy.querySelectorAll("a")) link.tabIndex = -1;
    list.append(copy);
  }
  viewport.classList.add("scrolling");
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
  select("#pause").onclick = () => {
    paused = !paused;
    if (paused) motion.pause();
    else motion.play();
    updateControl();
  };
  updateControl();
}

function feedStatus(offline = false) {
  const label = select("#status");
  const state = board.dataset;
  label.classList.toggle("warn", offline || "stale" in state);
  if (offline) label.textContent = "Reconnecting";
  else if ("loading" in state) label.textContent = "Connecting";
  else if ("stale" in state) {
    label.textContent = Number(state.online) > 0 ? "Partial" : state.updated ? "Cached" : "Offline";
  } else label.textContent = state.total ? state.total + " feeds online" : "";
}

// Retain the last good edition through network outages and server restarts.
async function refresh() {
  let retry = 60000;
  try {
    const response = await fetch(location.href, {cache: "no-cache", redirect: "error", signal: AbortSignal.timeout(10000)});
    if (!response.ok) throw new Error();
    const next = new DOMParser().parseFromString(await response.text(), "text/html");
    const {version, mount} = next.documentElement.dataset;
    if (!/^[a-f0-9]{64}$/.test(version)) throw new Error();
    if (version !== root.dataset.version || mount !== root.dataset.mount) {
      location.reload();
      return;
    }
    const incoming = next.querySelector("main");
    if (!incoming || incoming.className !== board.className) throw new Error();
    if (incoming.hasAttribute("data-loading")) retry = 2500;
    if (!incoming.dataset.updated && board.dataset.updated) throw new Error();

    // Compare the server markup before adding clock text or scrolling copies.
    const markup = incoming.outerHTML;
    if (markup !== edition) {
      const position = scrollPosition();
      board.replaceWith(incoming);
      board = incoming;
      edition = markup;
      if (board.classList.contains("cves")) fitCVEs();
      else layoutNews(position);
    }
    feedStatus();
  } catch {
    retry = 15000;
    feedStatus(true);
  }
  setTimeout(refresh, retry);
}

if (board.classList.contains("cves")) {
  fitCVEs();
  window.addEventListener("resize", fitCVEs);
} else {
  layoutNews();
  manual.addEventListener("change", () => layoutNews());
  setInterval(clock, 1000);
}
feedStatus();
setTimeout(refresh, board.hasAttribute("data-loading") ? 2000 : 60000);
