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
    "$OUTPUT_1" "$OUTPUT_2" "$TIMEZONE" "$NTP_SERVER" "$FIRMWARE_BASE"
'''


def fixture(work, board):
    # Substitute a local DT file in a temporary copy. Actual provisioning
    # has no environment variable that can fake the board identity.
    script = (ROOT / "settings.sh").read_text()
    path = work / "settings.sh"
    path.write_text(script.replace("/sys/firmware/devicetree/base/compatible", "./compatible"))
    if board:
        (work / "compatible").write_bytes(board.encode() + b"\0")
    return path


class ConfigTest(unittest.TestCase):
    def load(self, lines, *, board=None, valid=True, **overrides):
        with tempfile.TemporaryDirectory() as work:
            Path(work, ".env").write_text(lines)
            result = subprocess.run(
                ["bash", "-euo", "pipefail", "-c", SCRIPT, "test", fixture(Path(work), board)],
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
                    "HDMI-1", "HDMI-2", "Etc/UTC", "time.cloudflare.com",
                    "http://signage.example.org:8080/pi5"])

    def test_pi_model(self):
        config = "SIGNAGE_ORIGIN=http://signage.lan"
        for model in (4, 5):
            board = f"raspberrypi,{model}-model-b\0brcm,bcm271{model - 3}"
            expected = f"http://signage.lan:8080/pi{model}"
            self.assertEqual(self.load(config, board=board)[0], expected)
            self.assertEqual(self.load(config + f"\nSIGNAGE_PI_MODEL={model}")[0], expected)
        override = self.load(config + "\nSIGNAGE_PI_MODEL=4", SIGNAGE_PI_MODEL="5")
        self.assertEqual(override[0], "http://signage.lan:8080/pi5")
        for bad in ("3", "pi4", "4,5", "05"):
            self.load(config, SIGNAGE_PI_MODEL=bad, valid=False)

    def test_pi4_same_host(self):
        config = "SIGNAGE_ORIGIN=https://signage.example.org"
        board = "raspberrypi,4-model-b"
        values = self.load(config, board=board)
        self.assertEqual(values[0], "https://signage.example.org/pi4")
        self.assertEqual(values[3], "https://signage.example.org/screen/1/")
        self.assertEqual(values[-1], "http://signage.example.org/pi4")
        self.assertEqual(self.load(config, board=board, SIGNAGE_HTTP_PORT="9090")[-1],
                         "http://signage.example.org:9090/pi4")
        self.assertEqual(self.load("SIGNAGE_ORIGIN=http://signage.lan", board=board)[-1],
                         "http://signage.lan:8080/pi4")

    def test_pi4_relay(self):
        config = "SIGNAGE_ORIGIN=https://signage.example.org\nSIGNAGE_PI_MODEL=4"
        values = self.load(config + "\nSIGNAGE_PI4_BOOT_HOST=Relay.LAN")
        self.assertEqual(values[0], "https://signage.example.org/pi4")
        self.assertEqual(values[3], "https://signage.example.org/screen/1/")
        self.assertEqual(values[-1], "http://relay.lan:8080/pi4")
        self.assertEqual(self.load(config, SIGNAGE_PI4_BOOT_HOST="192.0.2.1",
                                   SIGNAGE_HTTP_PORT="80")[-1], "http://192.0.2.1/pi4")
        self.assertEqual(self.load(config, SIGNAGE_PI_MODEL="5", SIGNAGE_PI4_BOOT_HOST="relay")[-1],
                         "https://signage.example.org/pi5")
        for host in ("https://relay", "relay:8080", "relay/path", "-bad", "one..two"):
            self.load(config, SIGNAGE_PI4_BOOT_HOST=host, valid=False)

    def test_ntp_server(self):
        config = "SIGNAGE_ORIGIN=https://display.example.org\nSIGNAGE_NTP_SERVER=192.0.2.1"
        self.assertEqual(self.load(config)[8], "192.0.2.1")
        self.assertEqual(self.load(config, SIGNAGE_NTP_SERVER="ntp-1.lan")[8], "ntp-1.lan")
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


class EEPROMTest(unittest.TestCase):
    def prepare(self, board, *, firmware="firmware.bin", firmware_size=524288, error=None, **settings):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            fixture(work, board)
            (work / "private").mkdir()
            (work / "private/public.pem").write_text("test key")
            with (work / firmware).open("wb") as file:
                file.truncate(firmware_size)
            scripts = {
                "prepare-eeprom.sh": (ROOT / "prepare-eeprom.sh").read_text(),
                "rpi-eeprom-update": f'#!/bin/sh\n[ "$1" = -l ] && echo {firmware}',
                "rpi-eeprom-config": """#!/bin/sh
case "$#" in
    0) printf 'BOOT_UART=1\\nHTTP_CACERT_HASH=old\\nHTTP_PATH=old\\nNET_INSTALL_AT_POWER_ON=1\\n' ;;
    1) cat "$1" ;;
    7) [ "$1" = -c ] && [ "$5" = -o ] && cp "$2" "$6" ;;
    *) exit 1 ;;
esac
""",
            }
            for name, script in scripts.items():
                (work / name).write_text(script)
                (work / name).chmod(0o755)
            result = subprocess.run(
                ["./prepare-eeprom.sh"], cwd=work, text=True, capture_output=True,
                env={"PATH": f"{work}:{os.environ['PATH']}", "SIGNAGE_ORIGIN": "http://origin",
                     **settings})
            image = work / "private/pieeprom.bin"
            if error:
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(error, result.stderr)
                self.assertFalse(image.exists())
            else:
                self.assertEqual(result.returncode, 0, result.stderr)
                return image.read_text().splitlines()

    def test_model_guards(self):
        for board in (None, "raspberrypi,400", "raspberrypi,4-compute-module",
                      "raspberrypi,5-model-bogus", "raspberrypi,4-model-b-extra"):
            self.prepare(board, SIGNAGE_PI_MODEL="4", error="Run on the target")
        for model in (4, 5):
            board = f"raspberrypi,{model}-model-b"
            self.prepare(board, SIGNAGE_PI_MODEL=str(9 - model), error="does not match this")
            self.prepare(board, firmware_size=2097152 if model == 4 else 524288,
                         error="EEPROM image size")

    def test_pi4_http_boot_firmware(self):
        board = "raspberrypi,4-model-b"
        for date in ("2020-09-03", "2022-01-25", "2022-02-28"):
            self.prepare(board, firmware=f"pieeprom-{date}.bin", error="too old for Pi 4 HTTP boot")
        self.assertIn("HTTP_PATH=pi4", self.prepare(board, firmware="pieeprom-2022-03-10.bin"))

    def test_firmware_settings(self):
        board = "raspberrypi,4-model-b"
        self.assertIn("HTTP_PATH=pi4", self.prepare(board))
        config = self.prepare(board, SIGNAGE_ORIGIN="https://signage.example.org")
        self.assertEqual(config, ["BOOT_UART=1", "[all]", "BOOT_ORDER=0xf71",
                                  "NET_INSTALL_ENABLED=0", "HTTP_HOST=signage.example.org",
                                  "HTTP_PATH=pi4", "HTTP_PORT=80"])
        config = self.prepare(board, SIGNAGE_ORIGIN="https://origin",
                              SIGNAGE_PI4_BOOT_HOST="192.0.2.1", SIGNAGE_HTTP_PORT="9090")
        self.assertEqual(config, ["BOOT_UART=1", "[all]", "BOOT_ORDER=0xf71",
                                  "NET_INSTALL_ENABLED=0", "HTTP_HOST=192.0.2.1",
                                  "HTTP_PATH=pi4", "HTTP_PORT=9090"])
        for variant in ("raspberrypi,5-model-b", "raspberrypi,5-model-b-d0"):
            config = self.prepare(variant, firmware_size=2097152, SIGNAGE_PI4_BOOT_HOST="relay")
            self.assertIn("HTTP_PATH=pi5", config)
            self.assertIn("HTTP_HOST=origin", config)


if __name__ == "__main__":
    unittest.main()
