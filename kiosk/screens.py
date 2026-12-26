#!/usr/bin/python3
"""Keep one independent Chromium window on each physical HDMI connector."""
from pathlib import Path
import os
import re
import signal
import subprocess as sp
import sys
import time


def output(*args):
    return sp.check_output(args, text=True, timeout=10)


def run(*args):
    sp.run(args, check=True, timeout=10)


def connectors(names):
    result = {}
    for line in output("xrandr", "--query").splitlines():
        match = re.match(r"^(\S+) (connected|disconnected)\b(.*)", line)
        if not match or match[1] not in names:
            continue
        geo = re.search(r"(\d+)x(\d+)\+(\d+)\+(\d+)", match[3])
        if match[2] == "connected":
            result[match[1]] = tuple(map(int, geo.groups())) if geo else None
    return result


def arrange(names, attached):
    args = ["xrandr"]
    previous = None
    for name in names:
        if name not in attached:
            continue
        args += ["--output", name, "--auto"]
        args += ["--right-of", previous] if previous else ["--primary", "--pos", "0x0"]
        previous = name
    if previous:
        run(*args)


def windows():
    # Openbox's managed clients only. Match on PID, never on a page title.
    for line in output("wmctrl", "-lpG").splitlines():
        fields = line.split(maxsplit=7)
        if len(fields) >= 7:
            wid, _, pid, x, y, w, h = fields[:7]
            yield int(pid), wid, (int(w), int(h), int(x), int(y))


def place(wid, actual, target):
    w, h, x, y = target
    if actual[2:] != (x, y):
        run("wmctrl", "-ir", wid, "-b", "remove,fullscreen,maximized_vert")
        run("wmctrl", "-ir", wid, "-b", "remove,maximized_horz")
        time.sleep(0.1)
        run("wmctrl", "-ir", wid, "-e", f"0,{x},{y},{w-2},{h-2}")
        time.sleep(0.1)
    run("wmctrl", "-ir", wid, "-b", "add,fullscreen")


def stop(proc):
    if proc is not None and proc.poll() is None:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except sp.TimeoutExpired:
            proc.kill()
            proc.wait()


class Screen:
    def __init__(self, name, url):
        self.name = name
        self.url = url
        self.browser = self.probe = None
        self.retry = 0
        self.placed = None
        self.last_window = 0

    def close(self):
        stop(self.probe)
        stop(self.browser)
        self.browser = self.probe = self.placed = None

    def tick(self, geo, clients):
        if not geo:
            self.close()
            return
        now = time.monotonic()
        if self.browser is not None:
            if self.browser.poll() is not None:
                print(self.name, "browser stopped, restarting")
                self.close()
                self.retry = now + 3
                return
            for pid, wid, actual in clients:
                if pid != self.browser.pid:
                    continue
                self.last_window = now
                if self.placed != (wid, geo) or actual != geo:
                    place(wid, actual, geo)
                    self.placed = (wid, geo)
                return
            if now - self.last_window > 45:
                print(self.name, "no browser window, restarting")
                self.close()
                self.retry = now + 5
            return
        if now < self.retry:
            return
        # Probe each page independently so a late web server or clock sync
        # leaves no permanent Chromium network error at startup.
        if self.probe is None:
            self.probe = sp.Popen(["curl", "-fsS", "--max-time", "15",
                                   "-o", "/dev/null", self.url])
            return
        status = self.probe.poll()
        if status is None:
            return
        self.probe = None
        if status:
            self.retry = now + 10
            return
        w, h, x, y = geo
        profile = Path.home() / ".config" / ("kiosk-" + self.name)
        print(self.name, "starting browser at", geo)
        self.browser = sp.Popen([
            "chromium", "--kiosk", "--ozone-platform=x11",
            "--no-first-run", "--no-default-browser-check",
            "--hide-crash-restore-bubble", "--noerrdialogs",
            "--disable-backgrounding-occluded-windows",
            "--force-device-scale-factor=1", "--password-store=basic",
            "--disk-cache-size=33554432", f"--user-data-dir={profile}",
            f"--window-position={x},{y}", f"--window-size={w},{h}", f"--app={self.url}"
        ])
        self.last_window = now


def main():
    config = Path(sys.argv[1] if len(sys.argv) > 1 else "/etc/kiosk-screens")
    screens = [Screen(*row.split()) for row in config.read_text().splitlines() if row.strip()]
    names = [s.name for s in screens]
    if len(set(names)) != 2 or len(names) != 2:
        sys.exit("Configure exactly two distinct connectors")
    for args in [("s", "off"), ("s", "noblank"), ("-dpms",)]:
        sp.run(["xset", *args], check=False)
    wm = sp.Popen(["openbox", "--config-file", str(Path(__file__).with_name("openbox.xml"))])
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    before = None
    try:
        # A cold start can take longer than a second on a diskless system.
        deadline = time.monotonic() + 30
        while wm.poll() is None:
            ready = sp.run(["wmctrl", "-lpG"], stdout=sp.DEVNULL, stderr=sp.DEVNULL, timeout=5)
            if ready.returncode == 0:
                break
            if time.monotonic() >= deadline:
                sys.exit("Openbox did not become ready")
            time.sleep(0.25)
        while wm.poll() is None:
            attached = connectors(names)
            if set(attached) != before or None in attached.values():
                print("Connected outputs:", sorted(attached))
                arrange(names, attached)
                before = set(attached)
                attached = connectors(names)
            clients = list(windows())
            for screen in screens:
                screen.tick(attached.get(screen.name), clients)
            time.sleep(2)
        sys.exit("Openbox stopped")
    finally:
        for screen in screens:
            screen.close()
        stop(wm)


if __name__ == "__main__":
    os.environ["LC_ALL"] = "C.UTF-8"
    main()
