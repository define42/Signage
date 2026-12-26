#!/usr/bin/env python3
"""Check FAT packaging, EEPROM signatures and delivery using synthetic files."""
import argparse
import contextlib
import functools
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


@contextlib.contextmanager
def serve(base, container):
    if not container:
        public = base / "site"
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

    for name in ("Dockerfile", ".dockerignore", "compose.yaml"):
        shutil.copy(src / name, base)
    for name in ("web", "examples"):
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


def check_nginx(port, image_size):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    conn.request("GET", "/")
    home = conn.getresponse()
    assert home.status == 302 and home.headers["Location"] == "/screen/1/"
    home.read()
    for path in ("/healthz", "/screen/1/", "/screen/2/", "/custom/", "/pi5/boot.img"):
        conn.request("GET", path, headers={"Accept-Encoding": "gzip"})
        response = conn.getresponse()
        assert response.status == 200, (path, response.status)
        if path == "/pi5/boot.img":
            assert response.headers["Cache-Control"] == "no-store"
            assert response.headers["Content-Length"] == str(image_size)
            assert "Content-Encoding" not in response.headers
        response.read()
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
        shutil.copytree(src / "examples", base / "site")
        shutil.copytree(base / "site/screen/2", base / "site/custom")
        for file in ("check-server.sh", "settings.sh"):
            shutil.copy(src / file, base)
        with serve(base, container) as port:
            sp.check_call([base / "check-server.sh", "boot"], cwd=base, env=env)
            if container:
                check_nginx(port, (dist / "boot.img").stat().st_size)
        print("PASS: FAT, signing, signature verification and HTTP comparison.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--container", action="store_true", help="use Docker Compose and nginx")
    main(parser.parse_args().container)
