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

let current = 0;
let story = 0;
let paused = false;
let timer;

function showPage(step = 0) {
  const lists = [...document.querySelectorAll("ol")];
  const pages = list => Math.ceil(list.children.length / Number(list.dataset.size));
  const count = Math.max(1, ...lists.filter(list => list.dataset.size !== "1").map(pages));
  current = (current + step + count) % count;
  story += step;
  for (const list of lists) {
    const size = Number(list.dataset.size);
    const total = pages(list);
    const index = size === 1 ? story : current;
    const start = ((index % total + total) % total) * size;
    [...list.children].forEach((row, i) => { row.hidden = i < start || i >= start + size; });
    list.classList.add("ready");
  }
  select(".pager").hidden = !lists.some(list => pages(list) > 1);
  select("#page").textContent = "Page " + (current + 1) + " / " + count;
  const steps = select("#steps");
  steps.replaceChildren();
  for (let i = 0; i < count; i++) {
    const bar = document.createElement("span");
    if (i === current) bar.className = "active";
    steps.append(bar);
  }
}

function rotate(step) {
  showPage(step);
  clearInterval(timer);
  if (!paused) timer = setInterval(() => showPage(1), 20000);
}
select("#next").onclick = () => rotate(1);
select("#back").onclick = () => rotate(-1);
select("#pause").onclick = () => {
  paused = !paused;
  select("#pause").setAttribute("aria-label", paused ? "Resume rotation" : "Pause rotation");
  select("#pause path").setAttribute("d", paused ? "M6 4l9 6-9 6z" : "M7 5v10M13 5v10");
  rotate(0);
};

function feedStatus(offline = false) {
  const panels = [...document.querySelectorAll("section")];
  const active = panels.filter(panel => panel.dataset.updated && !panel.hasAttribute("data-stale"));
  const label = select("#status");
  label.classList.toggle("warn", offline || active.length < panels.length);
  label.textContent = offline ? "Reconnecting" : select(".loading") ? "Connecting" :
    active.length === panels.length ? active.length + " feeds online" : active.length + " of " + panels.length + " online";
  const updated = Math.max(...panels.map(panel => Number(panel.dataset.updated)));
  if (updated) select("#updated").textContent = "Last updated " + new Date(updated * 1000).toISOString().slice(11, 16) + " UTC";
  else select("#updated").textContent = select(".loading") ? "Checking sources" : "Waiting for updates";
}

// Keep the previous display if the Droplet is restarting or the network drops.
async function refresh() {
  let retry = 60000;
  try {
    const response = await fetch(location.href, {cache: "no-cache", signal: AbortSignal.timeout(10000)});
    if (!response.ok) throw new Error();
    const next = new DOMParser().parseFromString(await response.text(), "text/html");
    const panels = next.querySelectorAll("main section");
    if (panels.length !== document.querySelectorAll("main section").length) throw new Error();
    if (next.querySelector(".loading")) retry = 2500;
    for (const panel of panels) {
      const previous = select("main ." + panel.className);
      if (!previous) continue;
      if (!panel.dataset.updated && previous.dataset.updated) {
        previous.setAttribute("data-stale", "");
      } else {
        previous.replaceWith(panel);
      }
    }
    showPage();
    feedStatus();
  } catch {
    retry = 15000;
    feedStatus(true);
  }
  setTimeout(refresh, retry);
}
rotate(0);
feedStatus();
setTimeout(refresh, select(".loading") ? 2000 : 60000);
