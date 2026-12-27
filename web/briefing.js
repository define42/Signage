const root = document.documentElement;
let board = document.querySelector(".cves");
let edition = board?.outerHTML;

function fitCVEs() {
  const list = board.querySelector("ol");
  if (!list) return;
  list.classList.remove("compact");
  if (list.scrollHeight > list.clientHeight + 1) list.classList.add("compact");
}

function feedStatus(offline = false) {
  const label = board.querySelector("#status");
  const state = board.dataset;
  if (offline) label.textContent = "Reconnecting";
  else if ("loading" in state) label.textContent = "Connecting";
  else if ("stale" in state) label.textContent = state.updated ? "Cached" : "Offline";
  else label.textContent = "";
}

// Both screens check for deployments. Only the CVE page needs new content
// from this server. Leave the live map running between deployments.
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
    if (board) {
      const incoming = next.querySelector("main.cves");
      if (!incoming || (!incoming.dataset.updated && board.dataset.updated)) throw new Error();
      if (incoming.hasAttribute("data-loading")) retry = 2500;
      const markup = incoming.outerHTML;
      if (markup !== edition) {
        board.replaceWith(incoming);
        board = incoming;
        edition = markup;
        fitCVEs();
      }
      feedStatus();
    }
  } catch {
    retry = 15000;
    if (board) feedStatus(true);
  }
  setTimeout(refresh, retry);
}

if (board) {
  fitCVEs();
  window.addEventListener("resize", fitCVEs);
  feedStatus();
}
setTimeout(refresh, board?.hasAttribute("data-loading") ? 2000 : 60000);
