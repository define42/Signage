#!/usr/bin/env python3
"""Run inside an isolated dual-output Xorg dummy display with DUMMY0 and DUMMY1."""
import http.server
import os
from pathlib import Path
import signal
import subprocess as sp
import tempfile
import threading
import time

ROOT = Path(__file__).resolve().parents[1]


class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path not in ("/screen/1/", "/screen/2/"):
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(f"""<script>
            function observe() {{
                document.title = 'page{self.path[-2]} ' + innerWidth + 'x' + innerHeight;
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
    threading.Thread(target=server.serve_forever, daemon=True).start()
    cfg = Path(home) / "screens"
    cfg.write_text("".join(
        f"DUMMY{i-1} http://127.0.0.1:{server.server_port}/screen/{i}/\n"
        for i in [1, 2]))
    proc = sp.Popen(["/usr/bin/python3", "-u", ROOT / "kiosk/screens.py", cfg])
    try:
        initial = verify()
        os.kill(initial[1], signal.SIGTERM)
        restarted = verify(initial[1])
        assert restarted[2] == initial[2]
        print("PASS: both HTML viewports fill the correct outputs. Independent restart OK.")
    finally:
        proc.terminate()
        proc.wait(timeout=20)
        server.shutdown()
