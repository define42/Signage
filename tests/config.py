#!/usr/bin/env python3
"""Exercise the same settings reader used by the builder and EEPROM tooling."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = '''
source "$1"
printf '%s\n' "$BOOT_BASE" "$BOOT_HOST" "$BOOT_PORT" "$PAGE_1" "$PAGE_2" \
    "$OUTPUT_1" "$OUTPUT_2" "$TIMEZONE" "$NTP_SERVER"
'''


class ConfigTest(unittest.TestCase):
    def load(self, lines, *, valid=True, **overrides):
        with tempfile.TemporaryDirectory() as work:
            Path(work, ".env").write_text(lines)
            result = subprocess.run(
                ["bash", "-euo", "pipefail", "-c", SCRIPT, "test", ROOT / "settings.sh"],
                cwd=work, text=True, capture_output=True,
                env={"PATH": os.environ["PATH"], **overrides})
        self.assertEqual(result.returncode == 0, valid, result.stderr)
        return result.stdout.splitlines()

    def test_defaults(self):
        sample = (ROOT / ".env.example").read_text()
        self.assertIn("SIGNAGE_HTTP_PORT=8080", sample.splitlines())
        for config in (sample, "SIGNAGE_ORIGIN=http://signage.example.org"):
            with self.subTest(config=config):
                self.assertEqual(self.load(config), [
                    "http://signage.example.org:8080/pi5", "signage.example.org", "8080",
                    "http://signage.example.org:8080/screen/1/",
                    "http://signage.example.org:8080/screen/2/",
                    "HDMI-1", "HDMI-2", "Etc/UTC", "time.cloudflare.com"])

    def test_ntp_server(self):
        config = "SIGNAGE_ORIGIN=https://display.example.org\nSIGNAGE_NTP_SERVER=192.0.2.1"
        self.assertEqual(self.load(config)[-1], "192.0.2.1")
        self.assertEqual(self.load(config, SIGNAGE_NTP_SERVER="ntp-1.lan")[-1], "ntp-1.lan")
        for value in ("https://time.example", "ntp:123", "-o", "one two", "one..two"):
            self.load(config, SIGNAGE_NTP_SERVER=value, valid=False)

    def test_explicit_port_80(self):
        values = self.load("SIGNAGE_ORIGIN=http://192.0.2.1\nSIGNAGE_HTTP_PORT=80")
        self.assertEqual(values[:5], [
            "http://192.0.2.1/pi5", "192.0.2.1", "80",
            "http://192.0.2.1/screen/1/", "http://192.0.2.1/screen/2/"])

    def test_port_and_page(self):
        values = self.load("SIGNAGE_ORIGIN=http://192.0.2.1/\r\nSIGNAGE_HTTP_PORT=9090\r\n"
                           "SIGNAGE_PAGE_1=/dash/?v=2&screen=1")
        self.assertEqual(values[0], "http://192.0.2.1:9090/pi5")
        self.assertEqual(values[2], "9090")
        self.assertEqual(values[3], "http://192.0.2.1:9090/dash/?v=2&screen=1")

    def test_tls_and_environment_override(self):
        values = self.load("SIGNAGE_ORIGIN=http://192.0.2.1\nSIGNAGE_HTTP_PORT=8080",
                           SIGNAGE_ORIGIN="https://Display.Example.org",
                           SIGNAGE_PAGE_2="/board/", SIGNAGE_OUTPUT_2="HDMI-3")
        self.assertEqual(values[:3], ["https://display.example.org/pi5", "display.example.org", "443"])
        self.assertEqual(values[4], "https://display.example.org/board/")
        self.assertEqual(values[6], "HDMI-3")

    def test_invalid_configuration(self):
        for origin in ("", "host", "http://host:80", "https://host/path"):
            self.load(f"SIGNAGE_ORIGIN={origin}", valid=False)
        for option in ("SIGNAGE_HTTP_PORT=0", "SIGNAGE_HTTP_PORT=65536", "SIGNAGE_PAGE_1=//host",
                       "SIGNAGE_OUTPUT_1=HDMI-2", "SIGNAGE_TIMEZONE=../etc"):
            self.load("SIGNAGE_ORIGIN=http://display.example.org\n" + option, valid=False)


if __name__ == "__main__":
    unittest.main()
