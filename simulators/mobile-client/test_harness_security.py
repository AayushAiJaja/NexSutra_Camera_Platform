"""Deterministic security checks for the SIM-01 live acceptance harness."""
import json
from io import BytesIO
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import types
from unittest import TestCase, main
from unittest.mock import patch
from urllib.error import HTTPError
from urllib.request import HTTPBasicAuthHandler

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
# Harness helpers under test do not require a browser. Keep this unit suite
# runnable in minimal Python environments without Playwright installed.
playwright_stub = types.ModuleType("playwright")
playwright_sync_stub = types.ModuleType("playwright.sync_api")
playwright_sync_stub.sync_playwright = None
playwright_stub.sync_api = playwright_sync_stub
sys.modules.setdefault("playwright", playwright_stub)
sys.modules.setdefault("playwright.sync_api", playwright_sync_stub)
import test_simulator as harness  # noqa: E402


class HarnessSecurityTests(TestCase):
    def setUp(self):
        self.env = patch.dict(os.environ, {}, clear=True)
        self.env.start()

    def tearDown(self):
        self.env.stop()

    def test_project_name_must_be_unique_disposable_value(self):
        for value in (None, "sim01", "subpilot-short", "subpilot-safe_name"):
            with self.subTest(value=value):
                if value is None:
                    os.environ.pop("SIM01_ACCEPTANCE_PROJECT", None)
                else:
                    os.environ["SIM01_ACCEPTANCE_PROJECT"] = value
                with self.assertRaises(AssertionError):
                    harness._acceptance_project()
        os.environ["SIM01_ACCEPTANCE_PROJECT"] = "subpilot-a1b2c3d4"
        self.assertEqual(harness._acceptance_project(), "subpilot-a1b2c3d4")

    def test_missing_or_invalid_observer_credentials_fail_explicitly(self):
        os.environ["SIM01_MEDIAMTX_API"] = "http://127.0.0.1:19997"
        with self.assertRaisesRegex(harness.MediaMTXObservationError, "credentials are required"):
            harness._media_observer_opener()

        os.environ["SIM01_MEDIAMTX_OBSERVER_USERNAME"] = "test-observer"
        os.environ["SIM01_MEDIAMTX_OBSERVER_PASSWORD"] = "test-password"
        opener = harness._media_observer_opener()
        auth_handler = next(handler for handler in opener.handlers if isinstance(handler, HTTPBasicAuthHandler))
        self.assertEqual(auth_handler.passwd.find_user_password(None, "http://127.0.0.1:19997/v3/paths/list"), ("test-observer", "test-password"))
        with patch.object(harness, "_media_observer_opener", return_value=type("DeniedOpener", (), {
            "open": lambda _self, url, timeout: (_ for _ in ()).throw(HTTPError(url, 401, "Unauthorized", None, None))
        })()):
            with self.assertRaisesRegex(harness.MediaMTXObservationError, "authorization failed \\(HTTP 401\\)") as caught:
                harness._media_request("http://127.0.0.1:19997/v3/paths/list")
            self.assertNotIn("test-password", str(caught.exception))
        with patch.object(harness, "_media_observer_opener", return_value=type("AllowedOpener", (), {
            "open": lambda _self, _url, timeout: BytesIO(b'{"items": []}')
        })()):
            self.assertEqual(harness._media_request("http://127.0.0.1:19997/v3/paths/list"), {"items": []})

    def test_observer_service_failure_is_distinct_from_auth_failure(self):
        os.environ["SIM01_MEDIAMTX_API"] = "http://127.0.0.1:1"
        os.environ["SIM01_MEDIAMTX_OBSERVER_USERNAME"] = "observer"
        os.environ["SIM01_MEDIAMTX_OBSERVER_PASSWORD"] = "secret"
        with self.assertRaises(harness.MediaMTXUnavailableError):
            harness._media_request("http://127.0.0.1:1/v3/paths/list", timeout=0.1)

    def test_whep_diagnostics_capture_error_body_and_redact_sdp_credentials(self):
        class FakePage:
            def on(self, event, handler):
                if not hasattr(self, "handlers"):
                    self.handlers = {}
                self.handlers[event] = handler

            def evaluate(self, _script):
                return self.browser_diagnostics

        class FakeRequest:
            method = "POST"
            post_data = "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=ice-ufrag:offer-user\r\na=ice-pwd:offer-password\r\na=candidate:1 1 UDP 1 192.0.2.9 5000 typ host\r\n"

        class FakeResponse:
            url = "https://mediamtx.test/vlab-cam-001/whep"
            request = FakeRequest()
            status = 400
            headers = {"access-control-allow-origin": "https://subscriber.test"}

            def body(self):
                return b'{"error":"invalid SDP synthetic-error-secret"}'

        with tempfile.TemporaryDirectory(prefix="subpilot-whep-test-") as tmp:
            secrets_path = Path(tmp) / "secrets.json"
            secrets_path.write_text(json.dumps(["synthetic-error-secret", "offer-password", "offer-user"]))
            with patch.dict(os.environ, {"SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE": str(secrets_path)}):
                page = FakePage()
                harness._record_page_events(page)
                page.handlers["response"](FakeResponse())
                page.browser_diagnostics = [{
                    "status": 400,
                    "body": "MediaMTX: codecs not supported by client synthetic-error-secret a=ice-pwd:offer-password",
                }]
                event = harness._whep_diagnostic_events(page)[0]
        self.assertEqual(event["status"], 400)
        self.assertIn("codecs not supported by client", event["error_body"])
        self.assertIn("a=ice-pwd:[redacted]", event["error_body"])
        self.assertIn("a=ice-ufrag:[redacted]", event["offer_sdp"])
        self.assertIn("a=ice-pwd:[redacted]", event["offer_sdp"])
        self.assertNotIn("192.0.2.9", event["offer_sdp"])
        self.assertNotIn("synthetic-error-secret", json.dumps(event))
        self.assertNotIn("offer-password", json.dumps(event))

    def test_claim_secret_file_must_be_private_and_outside_repository(self):
        clients = [{"camera_id": f"TM-CAM-000{index}"} for index in range(5, 9)]
        with tempfile.TemporaryDirectory(prefix="subpilot-claim-test-") as directory:
            path = Path(directory) / "claims.json"
            path.write_text(json.dumps({client["camera_id"]: f"test-only-{client['camera_id']}" for client in clients}))
            path.chmod(0o600)
            os.environ["SIM01_CLAIM_SECRETS_FILE"] = str(path)
            secrets = harness._sim01_claim_secrets(clients)
            self.assertEqual(set(secrets), {client["camera_id"] for client in clients})
            path.chmod(0o640)
            with self.assertRaisesRegex(AssertionError, "mode-0600"):
                harness._sim01_claim_secrets(clients)

    def test_compose_overlay_never_falls_back_to_shared_sim01(self):
        os.environ["SIM01_ACCEPTANCE_PROJECT"] = "subpilot-a1b2c3d4"
        args = harness._fixture_compose()
        self.assertIn(str(HERE / "fixtures/compose.acceptance.yml"), args)
        self.assertNotIn(str(HERE / "fixtures/compose.sim01.yml"), args)

    def test_fault_injection_rejects_foreign_container_before_exec(self):
        os.environ["SIM01_ACCEPTANCE_PROJECT"] = "subpilot-a1b2c3d4"
        compose = ["docker", "compose", "-p", "subpilot-a1b2c3d4"]
        with patch.object(harness, "_assert_acceptance_project_isolated"), \
             patch.object(harness, "_fixture_compose", return_value=compose), \
             patch.object(harness.subprocess, "run", side_effect=[
                 subprocess.CompletedProcess([], 0, "container-123\n", ""),
                 subprocess.CompletedProcess([], 0, json.dumps({
                     "com.docker.compose.project": "sim01",
                     "com.docker.compose.service": "virtual-camera-lab",
                 }), ""),
             ]) as run:
            with self.assertRaisesRegex(AssertionError, "not owned by the requested disposable project"):
                harness._set_camera_fault("TM-CAM-0005", "interrupt")
        self.assertEqual(run.call_count, 2)
        self.assertNotIn("exec", run.call_args.args[0])

    def test_fault_injection_executes_only_verified_container_id(self):
        os.environ["SIM01_ACCEPTANCE_PROJECT"] = "subpilot-a1b2c3d4"
        compose = ["docker", "compose", "-p", "subpilot-a1b2c3d4"]
        labels = json.dumps({
            "com.docker.compose.project": "subpilot-a1b2c3d4",
            "com.docker.compose.service": "virtual-camera-lab",
        })
        with patch.object(harness, "_assert_acceptance_project_isolated"), \
             patch.object(harness, "_fixture_compose", return_value=compose), \
             patch.object(harness.subprocess, "run", side_effect=[
                 subprocess.CompletedProcess([], 0, "container-123\n", ""),
                 subprocess.CompletedProcess([], 0, labels, ""),
                 subprocess.CompletedProcess([], 0, "", ""),
             ]) as run:
            harness._set_camera_fault("TM-CAM-0005", "interrupt")
        self.assertEqual(run.call_count, 3)
        self.assertEqual(run.call_args.args[0][:3], ["docker", "exec", "container-123"])
        self.assertNotIn("compose", run.call_args.args[0])


if __name__ == "__main__":
    main()
