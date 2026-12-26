#!/usr/bin/env python3
"""Exercise hardware identity, query preservation and the supervisor heartbeat."""
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "kiosk"))
import screens

SERIAL = "0000000012ab34cd"
PAGE = "https://display.example.org:8443/screen2?view=a%20b#zone"


class IdentityTests(unittest.TestCase):
    def test_device_tree_precedence(self):
        for inputs in ([b"0000000012AB34CD\0 \n"],
                       [PermissionError(), b"0000000012ab34Cd\0"]):
            with self.subTest(inputs=inputs), patch.object(
                    Path, "read_bytes", autospec=True, side_effect=inputs) as read:
                self.assertEqual(screens.read_serial(), SERIAL)
                paths = [str(call.args[0]) for call in read.call_args_list]
                self.assertEqual(paths, ["/proc/device-tree/serial-number",
                                         "/sys/firmware/devicetree/base/serial-number"][:len(inputs)])

    def test_cpuinfo_serial_only(self):
        cpu = b"Revision : 1111111111111111\nSerial\t:  0000000012AB34CD \n"
        with patch.object(Path, "read_bytes", autospec=True,
                          side_effect=[FileNotFoundError(), b"invalid", cpu]) as read:
            self.assertEqual(screens.read_serial(), SERIAL)
            self.assertEqual(str(read.call_args.args[0]), "/proc/cpuinfo")

    def test_anonymous_on_missing_or_malformed_hardware(self):
        for bad in (b"", b"0" * 16, b"f" * 15, b"1" * 17, b"0x0123456789abcd",
                    b"0000000012ab34cg", b"01234567\x0089abcde", b"\xff" * 16):
            with self.subTest(bad=bad), patch.object(
                    Path, "read_bytes", side_effect=[bad, bad, b"Serial : " + bad]):
                self.assertIsNone(screens.read_serial())
        for cpu in (OSError(), b"Hardware: 1234567890abcdef\nSerialNumber: 1234567890abcdef"):
            with patch.object(Path, "read_bytes", side_effect=[OSError(), OSError(), cpu]):
                self.assertIsNone(screens.read_serial())

    def test_reserved_query_key(self):
        page = ("http://example.org:8080/custom%2Fpage?a=1&device=old&ticket=a+b%20c"
                "&a=2&%64evice=other&blank=&device&next=%26device%3Dv#top?device=fragment")
        prefix = ("http://example.org:8080/custom%2Fpage?a=1&ticket=a+b%20c"
                  "&a=2&blank=&next=%26device%3Dv")
        self.assertEqual(screens.device_url(page, SERIAL),
                         prefix + "&device=" + SERIAL + "#top?device=fragment")
        self.assertEqual(screens.device_url(page, None), prefix + "#top?device=fragment")
        self.assertEqual(screens.device_url(PAGE, None), PAGE)
        self.assertEqual(screens.device_url("https://example.org/screen1", SERIAL),
                         "https://example.org/screen1?device=" + SERIAL)


class HeartbeatTests(unittest.TestCase):
    @patch.object(screens.sp, "Popen")
    def test_anonymous_never_posts(self, popen):
        heartbeat = screens.Heartbeat(PAGE, None)
        heartbeat.tick()
        heartbeat.close()
        popen.assert_not_called()

    @patch.object(screens.sp, "Popen")
    @patch.object(screens.time, "monotonic")
    def test_immediate_nonblocking_then_every_30_seconds(self, clock, popen):
        heartbeat = screens.Heartbeat(PAGE, SERIAL)
        clock.return_value = 10
        heartbeat.tick()
        args = popen.call_args.args[0]
        self.assertEqual(args[-1], "https://display.example.org:8443/api/heartbeat")
        self.assertEqual(args[args.index("--data") + 1], "device=" + SERIAL)
        self.assertLess(float(args[args.index("--max-time") + 1]), 30)
        proc = popen.return_value
        proc.poll.return_value = None
        heartbeat.tick()
        proc.wait.assert_not_called()
        proc.communicate.assert_not_called()
        proc.poll.return_value = 22  # HTTP error
        clock.return_value = 39.9
        heartbeat.tick()
        self.assertEqual(popen.call_count, 1)
        clock.return_value = 40
        heartbeat.tick()
        self.assertEqual(popen.call_count, 2)
        clock.return_value = 70
        proc.poll.return_value = None
        heartbeat.tick()
        self.assertEqual(popen.call_count, 2, "never overlap requests")
        heartbeat.close()
        proc.terminate.assert_called_once()
        proc.wait.assert_called_once()
        self.assertIsNone(heartbeat.proc)

    @patch.object(screens.sp, "Popen", side_effect=OSError("cannot start curl"))
    @patch.object(screens.time, "monotonic", side_effect=[0, 1, 30])
    def test_spawn_failure_has_normal_backoff(self, clock, popen):
        heartbeat = screens.Heartbeat(PAGE, SERIAL)
        with patch("builtins.print"):
            for _ in range(3):
                heartbeat.tick()
        heartbeat.close()
        self.assertEqual(popen.call_count, 2)

    @patch.object(screens.sp, "Popen")
    def test_cleanup_reaps_unresponsive_process(self, popen):
        heartbeat = screens.Heartbeat(PAGE, SERIAL)
        heartbeat.tick()
        proc = popen.return_value
        proc.poll.return_value = None
        proc.wait.side_effect = [subprocess.TimeoutExpired("curl", 5), 0]
        heartbeat.close()
        proc.kill.assert_called_once()
        self.assertEqual(proc.wait.call_count, 2)


if __name__ == "__main__":
    unittest.main()
