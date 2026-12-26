#!/usr/bin/env python3
"""Check the App Platform image build's optional release fetch against a local TLS server."""
import functools
import hashlib
import http.server
import os
from pathlib import Path
import ssl
import subprocess as sp
import tempfile
import threading

script = Path(__file__).resolve().parents[1] / "web/fetch-release.sh"
with tempfile.TemporaryDirectory() as work:
    base = Path(work)
    cert, key = base / "cert.pem", base / "key.pem"
    sp.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
            "-keyout", key, "-out", cert], check=True, stderr=sp.PIPE)
    payload = b"fixture system"
    release_id = hashlib.sha256(payload).hexdigest()[:16]
    src = base / "public" / f"release-{release_id}"
    src.mkdir(parents=True)
    system = src / f"system-{release_id}.squashfs"
    system.write_bytes(payload)
    boot = src / "boot.img"
    boot.write_bytes(b"fixture boot")
    (src / "boot.sig").write_text(hashlib.sha256(boot.read_bytes()).hexdigest() + "\n")

    handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=src.parent)
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(cert, key)
        server.socket = ctx.wrap_socket(server.socket, server_side=True)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        url = f"https://127.0.0.1:{server.server_port}/{src.name}"

        def build(name, address, success, build_pi="0"):
            dest = base / name
            env = dict(os.environ, SIGNAGE_BUILD_PI=build_pi,
                       NO_PROXY="127.0.0.1", CURL_CA_BUNDLE=str(cert))
            if address is None:
                env.pop("SIGNAGE_RELEASE_URL", None)
            else:
                env["SIGNAGE_RELEASE_URL"] = address
            result = sp.run(["sh", script, dest], capture_output=True, timeout=30,
                            env=env)
            assert (result.returncode == 0) == success, (name, result.stderr)
            return {p.name: p.read_bytes() for p in dest.iterdir()}

        try:
            for i, blank in enumerate((None, "", '""', "''")):
                assert build(f"screens-only-{i}", blank, True) == {}
            origin = url.rsplit("/", 1)[0]
            assert build("pi-with-origin", origin, True, build_pi="1") == {}
            assert build("pi-with-release", url, True, build_pi="1") == {}
            build("origin-is-not-release", origin, False)
            assert build("full", url + "/", True) == {p.name: p.read_bytes() for p in src.iterdir()}
            build("bad-url", url.replace("https:", "http:"), False)
            build("bad-id", url + "z", False)
            system.write_bytes(b"wrong system")
            build("bad-system", url, False)
            system.write_bytes(payload)
            boot.write_bytes(b"wrong boot")
            build("bad-boot", url, False)
        finally:
            server.shutdown()
print("PASS: optional HTTPS release download and mismatch detection.")
