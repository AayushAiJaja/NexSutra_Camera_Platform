import json
import os
from pathlib import Path
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

from virtual_camera.service import CaptureWorker, probe_rtsp


class FFmpegEnvironmentTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def write_helper(self, body):
        helper = self.root / "synthetic-media-tool"
        helper.write_text("#!{}\n{}\n".format(sys.executable, body), encoding="utf-8")
        helper.chmod(0o700)
        return helper

    def sentinel_parent_environment(self):
        return patch.dict(os.environ, {
            "CAMERA_DEVICE_PROVISION_JSON": "synthetic-provision-sentinel",
            "CAMERA_AUTH_TOKEN": "synthetic-auth-sentinel",
            "ARBITRARY_SECRET_SENTINEL": "synthetic-arbitrary-sentinel",
        })

    def assert_isolated_environment(self, path):
        environment = json.loads(path.read_text(encoding="utf-8"))
        runtime_variables = {"LC_CTYPE", "__CF_USER_TEXT_ENCODING"}
        unexpected = set(environment) - runtime_variables
        if unexpected:
            self.fail("child inherited unexpected environment variable names: {}".format(sorted(unexpected)))

    def test_capture_worker_child_receives_isolated_environment_and_stops(self):
        environment_file = self.root / "capture-child-environment.json"
        helper = self.write_helper(
            "import json, os, sys, time\n"
            "open(sys.argv[1], 'w', encoding='utf-8').write(json.dumps(dict(os.environ)))\n"
            "time.sleep(30)"
        )
        worker = CaptureWorker(config=None, log_path=self.root / "capture.log", ffmpeg=str(helper))
        worker.command = lambda: [str(helper), str(environment_file)]
        with self.sentinel_parent_environment():
            worker.start()
            try:
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline and not environment_file.exists():
                    time.sleep(0.01)
                self.assertTrue(environment_file.exists(), "capture child did not write its environment record")
                self.assert_isolated_environment(environment_file)
            finally:
                worker.stop()
        self.assertEqual(worker.state(), "STOPPED")

    def test_rtsp_probe_child_receives_isolated_environment(self):
        environment_file = self.root / "probe-child-environment.json"
        helper = self.write_helper(
            "import json, os\n"
            "open({!r}, 'w', encoding='utf-8').write(json.dumps(dict(os.environ)))\n"
            "print(json.dumps({{'streams': [{{'codec_name': 'h264', 'width': 320, 'height': 240}}]}}))"
            .format(str(environment_file))
        )
        with self.sentinel_parent_environment(), patch("virtual_camera.service.shutil.which", return_value=str(helper)):
            result = probe_rtsp("rtsp://camera.test:8554/main")
        self.assertEqual(result["state"], "AVAILABLE")
        self.assertTrue(environment_file.exists(), "probe child did not write its environment record")
        self.assert_isolated_environment(environment_file)
