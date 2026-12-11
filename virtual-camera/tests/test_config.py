import unittest

from virtual_camera.config import from_env, load_dotenv


class ConfigurationTests(unittest.TestCase):
    def base(self):
        return {
            "VIDEO_DEVICE": "2",
            "VIRTUAL_CAMERA_USERNAME": "local-camera",
            "VIRTUAL_CAMERA_PASSWORD": "test-local-secret",
        }

    def test_camera_defaults_and_public_identity(self):
        config = from_env(self.base())
        self.assertEqual(config.video_device, "2")
        self.assertEqual((config.width, config.height, config.fps), (1280, 720, 30))
        self.assertEqual(config.onvif_url, "http://127.0.0.1:8081/onvif/device_service")
        self.assertEqual(config.manufacturer, "TechMind Lab")
        self.assertEqual(config.model, "MacBook Virtual Camera")

    def test_requires_camera_selection_and_rejects_credentials_in_rtsp_url(self):
        values = self.base()
        values.pop("VIDEO_DEVICE")
        with self.assertRaisesRegex(ValueError, "VIDEO_DEVICE"):
            from_env(values)
        values = self.base()
        values["RTSP_TARGET"] = "rtsp://user:password@127.0.0.1:8554/main"
        with self.assertRaisesRegex(ValueError, "without embedded credentials"):
            from_env(values)

    def test_origin_and_dimensions_are_validated(self):
        values = self.base()
        values["ONVIF_PUBLIC_HOST"] = "http://host:8081/path"
        with self.assertRaisesRegex(ValueError, "host:port"):
            from_env(values)
        values = self.base()
        values["VIDEO_WIDTH"] = "0"
        with self.assertRaisesRegex(ValueError, "VIDEO_WIDTH"):
            from_env(values)

    def test_dotenv_loader_does_not_override_existing_environment_or_execute(self):
        import tempfile
        from pathlib import Path

        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / ".env"
            path.write_text("VIDEO_DEVICE='Built-in Camera'\nONVIF_PASSWORD=$(touch /tmp/should-not-run)\n", encoding="utf-8")
            values = {"VIDEO_DEVICE": "4"}
            load_dotenv(path, values)
            self.assertEqual(values["VIDEO_DEVICE"], "4")
            self.assertEqual(values["ONVIF_PASSWORD"], "$(touch /tmp/should-not-run)")


if __name__ == "__main__":
    unittest.main()
