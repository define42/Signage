#!/usr/bin/env python3
"""Check optional Pi 5 and Pi 4 release downloads against a local TLS server."""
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


def release(directory, model):
    payload = f"Pi {model} fixture system".encode()
    release_id = hashlib.sha256(payload).hexdigest()[:16]
    src = directory / f"release-{release_id}"
    src.mkdir(parents=True)
    (src / f"system-{release_id}.squashfs").write_bytes(payload)
    boot = f"Pi {model} fixture boot".encode()
    (src / "boot.img").write_bytes(boot)
    (src / "boot.sig").write_text(hashlib.sha256(boot).hexdigest() + "\n")
    return src


def contents(directory):
    return {p.relative_to(directory): p.read_bytes() for p in directory.rglob("*") if p.is_file()}


with tempfile.TemporaryDirectory() as work:
    base = Path(work)
    cert, key = base / "cert.pem", base / "key.pem"
    sp.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
            "-keyout", key, "-out", cert], check=True, stderr=sp.PIPE)
    public = base / "public"
    pi5 = release(public, 5)
    pi4 = release(public / "pi4", 4)
    expected5 = contents(pi5)
    expected4 = {Path("pi4") / p: data for p, data in contents(pi4).items()}

    handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=public)
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(cert, key)
        server.socket = ctx.wrap_socket(server.socket, server_side=True)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        origin = f"https://127.0.0.1:{server.server_port}"
        url5 = f"{origin}/{pi5.name}"
        url4 = f"{origin}/pi4/{pi4.name}"

        def build(name, address5=None, address4=None, *, success=True, build_pi=False):
            dest = base / name
            env = dict(os.environ, SIGNAGE_BUILD_PI=str(int(build_pi)),
                       NO_PROXY="127.0.0.1", CURL_CA_BUNDLE=str(cert))
            for var, value in (("SIGNAGE_RELEASE_URL", address5),
                               ("SIGNAGE_PI4_RELEASE_URL", address4)):
                if value is None:
                    env.pop(var, None)
                else:
                    env[var] = value
            result = sp.run(["sh", script, dest], capture_output=True, timeout=30, env=env)
            assert (result.returncode == 0) == success, (name, result.stderr)
            return contents(dest)

        try:
            for i, blank in enumerate((None, "", '""', "''")):
                assert build(f"screens-only-{i}", blank, blank) == {}
            assert build("pi-with-origin", origin, origin, build_pi=True) == {}
            assert build("pi-with-releases", url5, url4, build_pi=True) == {}
            assert build("pi5-only", url5 + "/") == expected5
            assert build("pi4-only", address4=url4 + "/") == expected4
            assert build("both", url5, url4) == expected5 | expected4
            build("origin-is-not-release", origin, success=False)
            build("bad-url", url5.replace("https:", "http:"), success=False)
            build("bad-id", url5 + "z", success=False)
            build("bad-pi4-url", address4=url4.replace("https:", "http:"), success=False)
            build("bad-pi4-id", url5, url4 + "z", success=False)
            for model, src in ((4, pi4), (5, pi5)):
                for file in (next(src.glob("system-*.squashfs")), src / "boot.img"):
                    original = file.read_bytes()
                    file.write_bytes(b"mismatch")
                    build(f"bad-pi{model}-{file.name}", url5, url4, success=False)
                    file.write_bytes(original)
        finally:
            server.shutdown()
print("PASS: optional Pi 4 and Pi 5 HTTPS release downloads and mismatch detection.")
