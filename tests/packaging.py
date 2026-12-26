#!/usr/bin/env python3
"""Check FAT packaging, EEPROM signatures and delivery using synthetic files."""
import argparse
import contextlib
import functools
import http.client
import http.server
import json
import os
from pathlib import Path
import secrets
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
def serve(base, container, token):
    public = base / "site"
    public.mkdir()
    public.chmod(0o755)
    write_page(public, "custom", "Custom test page")
    if not container:
        write_page(public, "screen/1", "Plain server fixture")
        shutil.copytree(base / "boot", public / "pi5")
        handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=public)
        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
            configure(base, server.server_port)
            threading.Thread(target=server.serve_forever, daemon=True).start()
            try:
                yield server.server_port
            finally:
                server.shutdown()
        return

    for name in ("Dockerfile", ".dockerignore", "compose.yaml", "go.mod", "pack.sh"):
        shutil.copy(src / name, base)
    for name in ("web", "image", "ramfs", "kiosk"):
        shutil.copytree(src / name, base / name)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    configure(base, port)
    with (base / ".env").open("a") as config:
        config.write('SIGNAGE_DEVICES={"0123456789abcdef":{"name":"Lobby","screen1":"Welcome","screen2":"Schedule"}}\n')
        config.write(f"SIGNAGE_INVENTORY_TOKEN={token}\n")
    compose = ["docker", "compose", "-p", f"signage-test-{port}"]
    try:
        sp.run(compose + ["up", "-d", "--build", "--wait", "--wait-timeout", "60"],
               cwd=base, env=env, check=True)
        yield port
    finally:
        sp.run(compose + ["down", "--rmi", "local"], cwd=base, env=env, check=True)


def check_web(port, image_size, public, token):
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
    assert get("/screen/test.css").strip()
    assert "Custom test page" in get("/custom/")
    for number in (1, 2):
        for path in (f"/screen/{number}/", f"/screen{number}"):
            html = get(path)
            for value in (f"Screen {number}", f"HDMI {number - 1}", host):
                assert value in html, (path, value)

    device = "0123456789abcdef"
    assert "Welcome" in get(f"/screen1?device={device}")
    assert "Schedule" in get(f"/screen/2/?device={device}")
    conn.request("POST", "/api/heartbeat", f"device={device}",
                 {"Content-Type": "application/x-www-form-urlencoded"})
    beat = conn.getresponse()
    assert beat.status == 204 and not beat.read()
    conn.request("GET", "/api/devices", headers={"Authorization": f"Bearer {token}"})
    inventory = conn.getresponse()
    assert inventory.status == 200
    row, = json.load(inventory)
    assert row["device"] == device and row["name"] == "Lobby"
    assert row["online"] and row["last_seen"]

    write_page(public, "screen/1", "Override test page")
    write_page(public, f"devices/{device}/screen/1", "Lobby only")
    assert "Lobby only" in get(f"/screen1?device={device}")
    assert "Override test page" in get("/screen/1/")
    assert "Screen 2" in get("/screen/2/")

    conn.request("GET", "/pi5/boot.img", headers={"Accept-Encoding": "gzip"})
    image = conn.getresponse()
    assert image.status == 200, image.status
    assert image.headers["Cache-Control"] == "no-store"
    assert image.headers["Content-Length"] == str(image_size)
    assert "Content-Encoding" not in image.headers
    assert len(image.read()) == image_size
    conn.close()


def main(container):
    with tempfile.TemporaryDirectory() as work:
        base = Path(work)
        stage, keys, dist = (base / x for x in ["stage", "private", "boot"])
        for directory in (stage, keys, dist, stage / "overlays"):
            directory.mkdir()
        dist.chmod(0o755)
        files = ("config.txt", "kernel_2712.img", "overlays/overlay_map.dtb", "kiosk.gz")
        for name in files:
            (stage / name).write_bytes(b"fixture")
        (dist / "system-0123456789abcdef.squashfs").write_bytes(b"test system image")
        sp.check_call(["openssl", "genrsa", "-out", keys / "signing.pem", "2048"])
        sp.check_call(["openssl", "pkey", "-in", keys / "signing.pem", "-pubout",
                       "-out", keys / "public.pem"])
        sp.check_call([src / "pack.sh", stage, dist, keys])
        sp.check_call(["fsck.fat", "-n", dist / "boot.img"])
        for name in files:
            assert sp.check_output(["mtype", "-i", dist / "boot.img", "::/" + name]) == b"fixture"
        for file in ("check-server.sh", "settings.sh"):
            shutil.copy(src / file, base)
        token = secrets.token_hex(32)
        with serve(base, container, token) as port:
            sp.check_call([base / "check-server.sh", "boot"], cwd=base, env=env)
            if container:
                check_web(port, (dist / "boot.img").stat().st_size, base / "site", token)
        print("PASS: FAT, signing, signature verification and HTTP comparison.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--container", action="store_true", help="test the Go server with Docker Compose")
    main(parser.parse_args().container)
