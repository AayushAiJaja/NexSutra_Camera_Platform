import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest


ROOT = Path(__file__).resolve().parents[2]
CAMERA_PUBLISHER = ROOT / "virtual-devices/camera-001/publish.sh"
MAC_PUBLISHER = ROOT / "virtual-devices/mac-camera/publish.sh"
HEALTHCHECK = ROOT / "virtual-devices/camera-001/healthcheck.sh"


class StandaloneRTSPContainmentTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.marker = self.root / "ffmpeg-called.json"
        self.write_tool("ffmpeg")
        self.write_tool("ffprobe", output="h264\n")
        self.write_tool("curl", body="exit 0")
        self.write_tool("uname", output="Darwin\n")

    def write_tool(self, name, output="", body=None):
        marker = str(self.marker)
        body = body or (
            "import json, os, sys\n"
            "json.dump({{'argv': sys.argv[1:], 'env': dict(os.environ)}}, open({!r}, 'w'))\n"
            "print({!r}, end='')\n"
        ).format(marker, output)
        executable = self.bin / name
        executable.write_text(
            "#!/usr/bin/env python3\n" + body + "\n", encoding="utf-8"
        )
        executable.chmod(0o700)

    def env(self, rtsp_url):
        environment = os.environ.copy()
        environment["PATH"] = str(self.bin) + os.pathsep + environment.get("PATH", "/usr/bin:/bin")
        environment["RTSP_URL"] = rtsp_url
        environment["FFMPEG_CAPTURE"] = str(self.marker)
        environment["CAMERA_DEVICE_PROVISION_JSON"] = "synthetic-provision-sentinel"
        environment["CAMERA_AUTH_TOKEN"] = "synthetic-auth-sentinel"
        return environment

    def run_quick(self, script, rtsp_url):
        return subprocess.run(
            ["/bin/sh", str(script)], env=self.env(rtsp_url),
            capture_output=True, text=True, timeout=5,
        )

    def assert_no_sentinels(self, text):
        for sentinel in (
            "synthetic-user-sentinel", "synthetic-password-sentinel",
            "synthetic-provision-sentinel", "synthetic-auth-sentinel",
        ):
            self.assertNotIn(sentinel, text)

    def test_healthcheck_entrypoint_is_executable(self):
        self.assertTrue(os.access(HEALTHCHECK, os.X_OK), "container healthcheck entrypoint must be executable")

    def test_publisher_rejects_credential_url_before_ffmpeg(self):
        for url in (
            "rtsp://synthetic-user-sentinel:synthetic-password-sentinel@mediamtx:8554/cam001",
            "rtsp://mediamtx:8554/cam001?user=synthetic-user-sentinel&password=synthetic-password-sentinel",
            "rtsp://mediamtx:8554/cam001#synthetic-password-sentinel",
        ):
            with self.subTest(url_form="userinfo" if "@" in url else "query"):
                result = self.run_quick(CAMERA_PUBLISHER, url)
                self.assertNotEqual(0, result.returncode)
                self.assertFalse(self.marker.exists(), "FFmpeg started with a credential-bearing URL")
                self.assert_no_sentinels(result.stdout + result.stderr)

    def test_healthcheck_rejects_credential_url_before_ffprobe(self):
        for url in (
            "rtsp://synthetic-user-sentinel:synthetic-password-sentinel@mediamtx:8554/cam001",
            "rtsp://mediamtx:8554/cam001?token=synthetic-password-sentinel",
            "rtsp://mediamtx:8554/cam001#synthetic-password-sentinel",
        ):
            with self.subTest(url_form="userinfo" if "@" in url else "query"):
                result = self.run_quick(HEALTHCHECK, url)
                self.assertNotEqual(0, result.returncode)
                self.assertFalse(self.marker.exists(), "ffprobe started with a credential-bearing URL")
                self.assert_no_sentinels(result.stdout + result.stderr)

    def test_mac_publisher_rejects_credential_url_before_logging_or_ffmpeg(self):
        for url in (
            "rtsp://synthetic-user-sentinel:synthetic-password-sentinel@127.0.0.1:8554/macbook-cam",
            "rtsp://127.0.0.1:8554/macbook-cam?token=synthetic-password-sentinel",
            "rtsp://127.0.0.1:8554/macbook-cam#synthetic-password-sentinel",
        ):
            with self.subTest(url_form="userinfo" if "@" in url else "query"):
                process = subprocess.Popen(
                    ["/bin/sh", str(MAC_PUBLISHER)], env=self.env(url),
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                )
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline and process.poll() is None:
                    if self.marker.exists():
                        process.terminate()
                        break
                    time.sleep(0.01)
                stdout, stderr = process.communicate(timeout=5)
                self.assertFalse(self.marker.exists(), "Mac publisher started FFmpeg with credential-bearing URL")
                self.assert_no_sentinels(stdout + stderr)

    def test_mac_device_listing_does_not_pass_rtsp_credentials_to_ffmpeg(self):
        for url in (
            "rtsp://synthetic-user-sentinel:synthetic-password-sentinel@127.0.0.1:8554/macbook-cam",
            "rtsp://127.0.0.1:8554/macbook-cam?token=synthetic-password-sentinel",
            "rtsp://127.0.0.1:8554/macbook-cam#synthetic-password-sentinel",
        ):
            with self.subTest(url_form="userinfo" if "@" in url else "query_or_fragment"):
                self.marker.unlink(missing_ok=True)
                result = subprocess.run(
                    ["/bin/sh", str(MAC_PUBLISHER), "--list-devices"],
                    env=self.env(url), capture_output=True, text=True, timeout=5,
                )
                self.assertEqual(0, result.returncode, result.stderr)
                captured = json.loads(self.marker.read_text(encoding="utf-8"))
                self.assertNotIn("RTSP_URL", captured["env"])
                self.assert_no_sentinels(json.dumps(captured) + result.stdout + result.stderr)

    def test_credential_free_publisher_and_probe_keep_existing_behavior(self):
        url = "rtsp://mediamtx:8554/cam001"
        publisher = self.run_quick(CAMERA_PUBLISHER, url)
        self.assertEqual(0, publisher.returncode, publisher.stderr)
        captured = json.loads(self.marker.read_text(encoding="utf-8"))
        self.assertIn(url, captured["argv"])
        self.assertNotIn("RTSP_URL", captured["env"])
        self.assert_no_sentinels(json.dumps(captured))

        self.marker.unlink()
        probe = self.run_quick(HEALTHCHECK, url)
        self.assertEqual(0, probe.returncode, probe.stderr)
        captured = json.loads(self.marker.read_text(encoding="utf-8"))
        self.assertIn(url, captured["argv"])
        self.assertNotIn("RTSP_URL", captured["env"])
        self.assert_no_sentinels(json.dumps(captured))


if __name__ == "__main__":
    unittest.main()
