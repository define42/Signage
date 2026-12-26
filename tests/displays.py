#!/usr/bin/env python3
"""Run inside an isolated dual-output Xorg dummy display with DUMMY0 and DUMMY1."""
import http.server
import os
from pathlib import Path
import signal
import subprocess as sp
import sys
import tempfile
import threading
import time
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
SERIAL = "0000000012ab34cd"
PAGES = ("/screen/1/", "/screen2?view=a%20b&device=old&v=x%2By#details")
EXPECTED = (f"/screen/1/?device={SERIAL}", f"/screen2?view=a%20b&v=x%2By&device={SERIAL}")


if sys.argv[1:2] == ["--supervisor"]:
    # Keep the synthetic serial strictly inside the test process.
    sys.path.insert(0, str(ROOT / "kiosk"))
    import screens
    del sys.argv[1]
    os.environ["LC_ALL"] = "C.UTF-8"
    with patch.object(screens, "read_serial", side_effect=[SERIAL]):
        screens.main()
    sys.exit(0)


class Pages(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        self.server.posts.append((time.monotonic(), self.path, self.headers["Content-Type"], body))
        # A redirect must never forward the heartbeat or interrupt a browser.
        self.send_response(307)
        self.send_header("Location", "/unexpected")
        self.end_headers()

    def do_GET(self):
        if self.path not in EXPECTED:
            self.send_error(404)
            return
        page = EXPECTED.index(self.path) + 1
        client = "probe" if self.headers.get("User-Agent", "").startswith("curl/") else "browser"
        self.server.views.add((page, client))
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(f"""<script>
            function observe() {{
                document.title = 'page{page} ' + innerWidth + 'x' + innerHeight;
            }}
            window.onresize = observe;
            observe();
            </script>""".encode())

    def log_message(self, *_):
        pass


def verify(exclude=None):
    for _ in range(35):
        assert proc.poll() is None, "Kiosk supervisor exited"
        listing = sp.run(["wmctrl", "-lpG"], capture_output=True, text=True).stdout
        pids = {}
        for row in listing.splitlines():
            _, _, pid, x, y, w, h, _, title = row.split(maxsplit=8)
            for i in [1, 2]:
                if (f"page{i} 1280x720" in title and
                        [x, y, w, h] == [str(1280*(i-1)), "0", "1280", "720"]):
                    pids[i] = int(pid)
        if len(pids) == 2 and exclude not in pids.values():
            print(listing, flush=True)
            return pids
        time.sleep(1)
    raise RuntimeError(f"Missing full-screen views:\n{listing}")


with tempfile.TemporaryDirectory() as home:
    os.environ["HOME"] = home
    os.environ["XDG_CONFIG_HOME"] = home + "/.config"
    os.environ["XDG_CACHE_HOME"] = home + "/.cache"
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pages)
    server.posts = []
    server.views = set()
    threading.Thread(target=server.serve_forever, daemon=True).start()
    cfg = Path(home) / "screens"
    cfg.write_text("".join(
        f"DUMMY{i} http://127.0.0.1:{server.server_port}{path}\n"
        for i, path in enumerate(PAGES)))
    proc = sp.Popen(["/usr/bin/python3", "-Bu", __file__, "--supervisor", cfg])
    try:
        initial = verify()
        os.kill(initial[1], signal.SIGTERM)
        restarted = verify(initial[1])
        assert restarted[2] == initial[2]
        assert server.views == {(i, client) for i in (1, 2) for client in ("probe", "browser")}
        posts = server.posts.copy()
        assert posts
        for _, path, content_type, body in posts:
            assert path == "/api/heartbeat" and content_type == "application/x-www-form-urlencoded"
            assert body == f"device={SERIAL}".encode()
        # A slow test can span two periods. Restarting a browser must not
        # trigger a second heartbeat for this kiosk in the same period.
        for first, second in zip(posts, posts[1:]):
            assert second[0] - first[0] >= 29, posts
        print("PASS: two identified full-screen browsers, independent restart and kiosk heartbeat.")
    finally:
        proc.terminate()
        proc.wait(timeout=20)
        server.shutdown()
        server.server_close()
