#!/usr/bin/env python3
"""Check FAT packaging, EEPROM signatures and delivery using synthetic files."""
import argparse
import contextlib
import functools
import hashlib
import http.client
import http.server
import os
from pathlib import Path
import shutil
import socket
import subprocess as sp
import tempfile
import threading

src = Path(__file__).resolve().parents[1]
env = {k: v for k, v in os.environ.items() if not k.startswith("SIGNAGE_")}


def configure(base, port):
    (base / ".env").write_text(
        f"SIGNAGE_ORIGIN=http://127.0.0.1\nSIGNAGE_HTTP_PORT={port}\n"
        "SIGNAGE_CONTENT_DIR=./site\nSIGNAGE_PAGE_2=/custom/\n")


def write_page(public, path, text):
    # The container serves bind-mounted files as an unprivileged user.
    directory = public
    for part in path.split("/"):
        directory = directory / part
        directory.mkdir(exist_ok=True)
        directory.chmod(0o755)
    index = directory / "index.html"
    index.write_text(f"<h1>{text}</h1>")
    index.chmod(0o644)


@contextlib.contextmanager
def serve(base, container):
    public = base / "site"
    public.mkdir()
    public.chmod(0o755)
    write_page(public, "custom", "Custom test page")
    if not container:
        write_page(public, "screen/1", "Plain server fixture")
        shutil.copytree(base / "boot", public / "pi5", ignore=shutil.ignore_patterns("pi4"))
        shutil.copytree(base / "boot/pi4", public / "pi4")
        handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=public)
        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
            configure(base, server.server_port)
            threading.Thread(target=server.serve_forever, daemon=True).start()
            try:
                yield server.server_port
            finally:
                server.shutdown()
        return

    for name in ("Dockerfile", ".dockerignore", "compose.yaml", "go.mod", "go.sum", "pack.sh"):
        shutil.copy(src / name, base)
    for name in ("web", "image", "ramfs", "kiosk"):
        shutil.copytree(src / name, base / name)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    configure(base, port)
    compose = ["docker", "compose", "-p", f"signage-test-{port}"]
    try:
        sp.run(compose + ["up", "-d", "--build", "--wait", "--wait-timeout", "60"],
               cwd=base, env=env, check=True)
        yield port
    finally:
        sp.run(compose + ["down", "--rmi", "local"], cwd=base, env=env, check=True)


def check_web(port, releases, public):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    host = f"signage-test.invalid:{port}"

    def get(path):
        conn.request("GET", path, headers={"Host": host})
        response = conn.getresponse()
        assert response.status == 200, (path, response.status)
        return response.read().decode()

    conn.request("GET", "/")
    home = conn.getresponse()
    assert home.status == 302 and home.headers["Location"] == "/screen/1/"
    home.read()
    get("/healthz")
    for asset in ("briefing.css", "screen.css", "briefing.js", "screen.js"):
        assert get(f"/screen/{asset}").strip(), asset
    assert "Custom test page" in get("/custom/")
    screens = {
        1: ("<h1>CVE briefing</h1>", "/screen/briefing.css", "/screen/briefing.js"),
        2: ('<iframe', 'title="Live flights over Denmark"',
            'data-url="https://adsb.lol/?lat=56.15&amp;lon=11.4',
            "/screen/screen.css", "/screen/briefing.js", "/screen/screen.js"),
    }
    for number, expected in screens.items():
        for path in (f"/screen/{number}/", f"/screen{number}"):
            html = get(path)
            for value in expected:
                assert value in html, (path, value)
            if number == 1:
                assert "adsb.lol" not in html and "/screen/screen.js" not in html, path

    write_page(public, "screen/1", "Override test page")
    assert "Override test page" in get("/screen/1/")
    assert 'title="Live flights over Denmark"' in get("/screen/2/")

    for model, release in releases.items():
        image_size = (release / "boot.img").stat().st_size
        conn.request("GET", f"/pi{model}/boot.img", headers={"Accept-Encoding": "gzip"})
        image = conn.getresponse()
        assert image.status == 200, image.status
        assert image.headers["Cache-Control"] == "no-store"
        assert image.headers["Content-Length"] == str(image_size)
        assert "Content-Encoding" not in image.headers
        assert len(image.read()) == image_size

        other = 4 if model == 5 else 5
        system = next(release.glob("system-*.squashfs"))
        for path in (f"/pi{other}/{system.name}", f"/pi{other}/pi{model}/boot.img"):
            conn.request("GET", path)
            response = conn.getresponse()
            assert response.status == 404, (path, response.status)
            response.read()
    conn.close()


def pack(base, keys, model):
    stage = base / f"stage-{model}"
    (stage / "overlays").mkdir(parents=True)
    dist = base / "boot" if model == 5 else base / "boot/pi4"
    dist.mkdir()
    dist.chmod(0o755)
    kernel = "kernel_2712.img" if model == 5 else "kernel8.img"
    files = ("config.txt", kernel, "overlays/overlay_map.dtb", "kiosk.gz")
    fixture = f"Pi {model} fixture".encode()
    for name in files:
        (stage / name).write_bytes(fixture)
    system = f"Pi {model} system".encode()
    release_id = hashlib.sha256(system).hexdigest()[:16]
    (dist / f"system-{release_id}.squashfs").write_bytes(system)
    sp.check_call([src / "pack.sh", stage, dist, keys])
    sp.check_call(["fsck.fat", "-n", dist / "boot.img"])
    for name in files:
        assert sp.check_output(["mtype", "-i", dist / "boot.img", "::/" + name]) == fixture
    return dist


def main(container):
    with tempfile.TemporaryDirectory() as work:
        base = Path(work)
        keys = base / "private"
        keys.mkdir()
        sp.check_call(["openssl", "genrsa", "-out", keys / "signing.pem", "2048"])
        sp.check_call(["openssl", "pkey", "-in", keys / "signing.pem", "-pubout",
                       "-out", keys / "public.pem"])
        releases = {model: pack(base, keys, model) for model in (5, 4)}
        for file in ("check-server.sh", "settings.sh", "verify-boot.sh"):
            shutil.copy(src / file, base)
        with serve(base, container) as port:
            # An off-device invocation without a model keeps the Pi 5 URL.
            if not Path("/proc/device-tree/model").exists():
                sp.check_call([base / "check-server.sh", "boot"], cwd=base, env=env)
            for model, release in releases.items():
                sp.check_call([base / "check-server.sh", release], cwd=base,
                              env=dict(env, SIGNAGE_PI_MODEL=str(model)))
            if container:
                check_web(port, releases, base / "site")
        print("PASS: Pi 4 and Pi 5 FAT, signing, signature verification and HTTP comparison.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--container", action="store_true", help="test the Go server with Docker Compose")
    main(parser.parse_args().container)
