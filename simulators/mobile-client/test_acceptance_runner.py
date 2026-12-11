"""Deterministic tests for isolated acceptance environment generation."""

import importlib.util
import hashlib
import io
import json
import os
import subprocess
import sys
import ssl
import datetime as dt
from pathlib import Path
import tempfile
import unittest
from unittest import mock
from odm_acceptance_runtime import (post_subscriber_command, wait_for_authenticated_agent,
                                    wait_for_device_command_ready)


ROOT = Path(__file__).resolve().parents[2]
RUNNER = ROOT / "isp_management_abstraction/scripts/run-subscriber-acceptance.py"
SPEC = importlib.util.spec_from_file_location("subscriber_acceptance_runner", RUNNER)
runner = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(runner)
PROVISIONER = ROOT / "simulators/mobile-client/fixtures/acceptance/provision.py"
PROVISIONER_SPEC = importlib.util.spec_from_file_location("subscriber_acceptance_provisioner", PROVISIONER)
provisioner = importlib.util.module_from_spec(PROVISIONER_SPEC)
PROVISIONER_SPEC.loader.exec_module(provisioner)
EXPECTED_ODM_IDENTITIES = [
    {"subscriber_id":"subscriber-a", "tenant_id":"tenant-a", "device_id":"device-a", "camera_id":"camera-a"},
    {"subscriber_id":"subscriber-b", "tenant_id":"tenant-b", "device_id":"device-b", "camera_id":"camera-b"},
]
EXPECTED_ODM_INVALID_TARGET = {"device_id": "device-a", "camera_id": "camera-a"}
def expected_odm_host_media_observation(result):
    return {
        "status": "PASS", "camera_id": "camera-a", "path": "odm-agent-9001",
        "ready": False, "publisher": False, "readers": 0,
        "project": result["project"], "run_id": result["run_id"],
        "source_sha": result["source_sha"],
        "source_fingerprint": result["source_fingerprint"],
    }


def network_endpoint_fixture(endpoint_key, container_id, endpoint_id, project, name):
    network_id = "9" * 64
    network_name = "subpilot_default"
    network = {"Id": network_id, "Name": network_name,
               "Containers": {endpoint_key: {"Name": name, "EndpointID": endpoint_id}}}
    container = {"Id": container_id, "Name": "/" + name,
                 "Config": {"Labels": {"com.docker.compose.project": project}},
                 "NetworkSettings": {"Networks": {network_name: {"NetworkID": network_id, "EndpointID": endpoint_id}}}}
    return network, container


def valid_odm_browser_result():
    source_sha = "a" * 40
    subscribers = [
        {"subscriber_id": "subscriber-a", "tenant_id": "tenant-a", "device_id": "device-a",
         "camera_id": "camera-a", "path": "camera-a", "reader_observed": True,
         "grant_count": 1, "grants": [{"camera_id": "camera-a", "issued_at": "2026-01-01T00:00:00Z", "expires_at": "2026-01-01T00:01:00Z"}],
         "renewals": [{"at_utc": "2026-01-01T00:00:30Z", "status": 200}, {"at_utc": "2026-01-01T00:01:00Z", "status": 200}],
         "initial": {"decoded_frames": 100, "current_time": 10.0},
         "final_60s": {"decoded_frames": 2100, "current_time": 70.0},
         "restart_rounds": [{"round": index, "reader_reacquired": True,
                             "grant_issued": True, "decoded_frames": 25}
                            for index in range(1, 6)],
         "logout_revocation": {"session_status": 401, "renewal_status": 401,
                               "whep_replay_status": 401, "relogin": "PASS",
                               "playback_recovered": True}},
        {"subscriber_id": "subscriber-b", "tenant_id": "tenant-b", "device_id": "device-b",
         "camera_id": "camera-b", "path": "camera-b", "reader_observed": True,
         "grant_count": 1, "grants": [{"camera_id": "camera-b", "issued_at": "2026-01-01T00:00:00Z", "expires_at": "2026-01-01T00:01:00Z"}],
         "renewals": [{"at_utc": "2026-01-01T00:00:30Z", "status": 200}, {"at_utc": "2026-01-01T00:01:00Z", "status": 200}],
         "initial": {"decoded_frames": 100, "current_time": 10.0},
         "final_60s": {"decoded_frames": 2100, "current_time": 70.0},
         "restart_rounds": [{"round": index, "reader_reacquired": True,
                             "grant_issued": True, "decoded_frames": 25}
                            for index in range(1, 6)],
         "logout_revocation": {"session_status": 401, "renewal_status": 401,
                               "whep_replay_status": 401, "relogin": "PASS",
                               "playback_recovered": True}},
    ]
    observations = [
        {"subscriber_id": item["subscriber_id"], "camera_id": item["camera_id"],
         "owned_camera_count": 1} for item in subscribers
    ]
    playback = [
        {"subscriber_id": item["subscriber_id"], "camera_id": item["camera_id"],
         "path": item["camera_id"], "codec": "VP8", "decoded_frames": 200,
         "content_fingerprint": item["camera_id"] + "-fingerprint", "width": 640, "height": 360}
        for item in subscribers
    ]
    cases = [
        {"id": "ODM-ACC-TC-006", "status": "PASS", "observations": observations},
        {"id": "ODM-ACC-TC-009", "status": "PASS", "directions": 2},
        {"id": "ODM-ACC-TC-002", "status": "PASS", "publisher_absent_for_seconds": 30,
         "reader_set_unchanged": True, "agent_container_status_after_observation": "running",
         "owner_command_status": 503,
         "signaling_camera_id_before": "camera-a", "signaling_camera_id_after": "camera-a",
         "media_path_camera_id": "camera-a",
         "events": [
             {"event":"invalid-enrollment-observation-start","at_utc":"2026-01-01T00:00:00Z","elapsed_seconds":0.0},
             {"event":"media-signaling-status-observed","at_utc":"2026-01-01T00:00:01Z","elapsed_seconds":1.0,"state":"offline"},
             {"event":"owner-start-stream-issued","at_utc":"2026-01-01T00:00:02Z","elapsed_seconds":2.0,"camera_id":"camera-a"},
             {"event":"owner-command-returned","at_utc":"2026-01-01T00:00:03Z","elapsed_seconds":3.0,"http_status":503,"camera_id":"camera-a"},
             {"event":"publisher-reader-absence-confirmed","at_utc":"2026-01-01T00:00:33Z","elapsed_seconds":33.0}],
         "signaling_state_before_owner_command": "offline", "signaling_state_after_observation": "offline"},
        {"id": "ODM-ACC-TC-007", "status": "PASS", "observations": playback},
        {"id": "ODM-ACC-TC-009-FOREIGN-GRANT", "status": "PASS", "directions": 2},
        {"id": "ODM-ACC-TC-007-60S", "status": "PASS", "advancing_seconds": 60.1,
         "content_changed": [True, True]},
        {"id": "ODM-ACC-TC-008", "status": "PASS", "restart_rounds_per_subscriber": 5,
         "reader_cleanup_each_stop": True},
        {"id": "ODM-ACC-TC-012", "status": "PASS", "logout_revoked_grants_and_relogin_recovered": True},
    ]
    for case in cases:
        case["source_sha"] = source_sha
    return {
        "case_id": "ODM-ACC-TC-006-009-012-BROWSER",
        "task_id": "NEX-ODM-ACCEPTANCE-HARNESS-003",
        "specification": "NEX-ODM-ACCEPTANCE-SPEC-001",
        "specification_version": "1.1.0",
        "harness_specification": "NEX-ODM-ACCEPTANCE-SPEC-003",
        "harness_specification_version": "1.0.1",
        "slice_specification": "NEX-ODM-ACCEPTANCE-HARNESS-003A-ADDENDUM-001",
        "slice_specification_version": "1.0.1",
        "integrity_schema_version": "1.2.0",
        "project": "subpilot-test-123",
        "source_sha": source_sha,
        "source_fingerprint": "b" * 64,
        "run_id": "f" * 32,
        "status": "PASS",
        "cases": cases,
        "subscribers": subscribers,
        "authorization_denials": [{"subscriber_id": item["subscriber_id"],
            "other_subscriber_id": subscribers[1 - index]["subscriber_id"],
            "other_camera_id": "camera-b" if index == 0 else "camera-a",
            "camera_id": "camera-b" if index == 0 else "camera-a",
            "camera_list_excluded": True, "detail_status": 403,
            "grant_status": 403, "command_status": 403}
            for index, item in enumerate(subscribers)],
        "cross_grant_whep_denials": [
            {"subscriber_id": item["subscriber_id"], "camera_id": item["camera_id"],
             "grant_owner_subscriber_id": subscribers[1 - index]["subscriber_id"],
             "status": 403, "reader_set_unchanged": True, "grant_cleanup_status": 204}
            for index, item in enumerate(subscribers)],
        "cleanup": {"status": "PASS", "readers_removed": True},
    }


EXPECTED_ODM_HOST_MEDIA_OBSERVATION = {
    "status": "PASS", "camera_id": "camera-a", "path": "odm-agent-9001",
    "ready": False, "publisher": False, "readers": 0,
    "project": "subpilot-test-123", "run_id": "f" * 32,
    "source_sha": "a" * 40, "source_fingerprint": "b" * 64,
}


class AcceptanceRunnerTests(unittest.TestCase):
    def test_browser_command_probe_binds_identity_csrf_origin_and_remaining_timeout(self):
        class Response:
            status = 200

            @staticmethod
            def json():
                return {"type": "command_response", "success": True}

        class Request:
            call = None

            def post(self, url, **kwargs):
                self.call = (url, kwargs)
                return Response()

        request = Request()
        result = post_subscriber_command(request, api_base="https://camera.example.test",
            subscriber_id="sub/one", camera_id="camera/one", csrf_token="synthetic-csrf",
            command="get_capabilities", origin="https://camera.example.test", timeout_seconds=0.375)
        self.assertEqual(result, {"status": 200,
            "body": {"type": "command_response", "success": True}})
        url, kwargs = request.call
        self.assertIn("sub%2Fone", url)
        self.assertIn("camera%2Fone", url)
        self.assertEqual(kwargs["data"], {"command": "get_capabilities"})
        self.assertEqual(kwargs["headers"], {"Origin": "https://camera.example.test",
                                              "X-CSRF-Token": "synthetic-csrf"})
        self.assertEqual(kwargs["timeout"], 375)

    def test_host_specification_manifest_pins_the_reviewed_addendum(self):
        self.assertEqual(runner.ODM_HOST_SPECIFICATIONS, {
            "NEX-ODM-ACCEPTANCE-SPEC-001": "1.1.0",
            "NEX-ODM-ACCEPTANCE-SPEC-002": "1.0.0",
            "NEX-ODM-ACCEPTANCE-SPEC-003": "1.0.1",
            "NEX-ODM-ACCEPTANCE-HARNESS-003A-ADDENDUM-001": "1.0.1",
            "NEX-ODM-VERIFIER-INTEGRITY-SCHEMA-001": "1.2.0",
        })

    def test_browser_compose_passes_all_host_pinned_slice_metadata(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml").read_text()
        browser = compose.split("  acceptance-browser:\n", 1)[1].split("\n  acceptance-provisioner:", 1)[0]
        for key in ("ODM_ACCEPTANCE_SLICE_SPEC", "ODM_ACCEPTANCE_SLICE_SPEC_VERSION",
                    "ODM_INTEGRITY_SCHEMA_VERSION"):
            self.assertIn(f"{key}: ${{{key}:?", browser)

    def test_only_readiness_probe_uses_api_request_context(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text(encoding="utf-8")
        regular = source.split("def _sim01_subscriber_command(", 1)[1].split(
            "def _sim01_bounded_subscriber_command(", 1)[0]
        bounded = source.split("def _sim01_bounded_subscriber_command(", 1)[1].split(
            "def _prepare_sim01_subscriber(", 1)[0]
        self.assertIn("page.evaluate(", regular)
        self.assertIn("page.context.request", bounded)
        self.assertNotIn("page.context.request", regular)

    def test_odm_browser_mounts_slice_runtime_helper_read_only(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml").read_text()
        browser = compose.split("  acceptance-browser:\n", 1)[1].split("\n  acceptance-provisioner:", 1)[0]
        self.assertIn("/simulators/mobile-client/odm_acceptance_runtime.py:/tests/odm_acceptance_runtime.py:ro", browser)

    def test_agent_restart_wait_requires_host_observed_authenticated_state(self):
        now = [0.0]
        # This is the serialized signaling.CameraStatus returned by the configured
        # camera-webrtc-server endpoint: authenticated WSS state plus server heartbeat.
        states = [
            {"camera_id": "camera-a", "camera_state": "offline", "agent_container_status": "running",
             "agent_container_id": "a" * 64, "last_seen_at": "2026-12-09T05:00:02Z"},
            {"camera_id": "camera-a", "camera_state": "signaling", "agent_container_status": "running",
             "agent_container_id": "a" * 64, "last_seen_at": "2026-12-09T05:00:02Z"},
            {"camera_id": "camera-a", "camera_state": "online", "agent_container_status": "running",
             "agent_container_id": "a" * 64, "last_seen_at": "2026-12-09T05:00:02Z"},
        ]
        waits = []

        def wait(seconds):
            waits.append(seconds)
            now[0] += seconds

        result = wait_for_authenticated_agent(camera_id="camera-a", observe=lambda remaining: states.pop(0),
            wait=wait, timeout_seconds=2, monotonic=lambda: now[0],
            expected_agent_container_id="a" * 64,
            minimum_last_seen_at="2026-12-09T05:00:01Z")
        self.assertEqual(result["status"], "PASS")
        self.assertEqual(result["camera_id"], "camera-a")
        self.assertEqual(len(result["observations"]), 3)
        self.assertEqual(len(waits), 2)

    def test_agent_restart_wait_fails_closed_for_wrong_identity_or_timeout(self):
        now = [0.0]
        observation = {"camera_id": "camera-b", "camera_state": "online",
                       "agent_container_status": "running"}

        def wait(seconds):
            now[0] += seconds

        with self.assertRaisesRegex(TimeoutError, "authenticated signaling"):
            wait_for_authenticated_agent(camera_id="camera-a", observe=lambda remaining: observation,
                wait=wait, timeout_seconds=0.5, monotonic=lambda: now[0],
                expected_agent_container_id="a" * 64,
                minimum_last_seen_at="2026-12-09T05:00:01Z")

    def test_agent_restart_readiness_rejects_late_observation(self):
        now = [0.0]
        budgets = []

        def observe(remaining):
            budgets.append(remaining)
            now[0] += 1.01
            return {"camera_id": "camera-a", "camera_state": "online",
                    "agent_container_status": "running",
                    "agent_container_id": "a" * 64,
                    "last_seen_at": "2026-12-09T05:00:02Z"}

        with self.assertRaisesRegex(TimeoutError, "deadline"):
            wait_for_authenticated_agent(camera_id="camera-a", observe=observe,
                wait=lambda seconds: None, timeout_seconds=1, monotonic=lambda: now[0],
                expected_agent_container_id="a" * 64,
                minimum_last_seen_at="2026-12-09T05:00:01Z")
        self.assertEqual(len(budgets), 1)
        self.assertGreater(budgets[0], 0)

    def test_agent_restart_readiness_requires_replacement_generation_and_new_signaling_heartbeat(self):
        now = [0.0]
        states = [
            {"camera_id": "camera-a", "camera_state": "online",
             "agent_container_status": "running", "agent_container_id": "b" * 64,
             "last_seen_at": "2026-12-09T05:00:02Z"},
            {"camera_id": "camera-a", "camera_state": "online",
             "agent_container_status": "running", "agent_container_id": "a" * 64,
             "last_seen_at": "2026-12-09T05:00:00Z"},
            {"camera_id": "camera-a", "camera_state": "online",
             "agent_container_status": "running", "agent_container_id": "a" * 64,
             "last_seen_at": "2026-12-09T05:00:02Z"},
        ]

        def wait(seconds):
            now[0] += seconds

        result = wait_for_authenticated_agent(camera_id="camera-a", observe=lambda remaining: states.pop(0),
            wait=wait, timeout_seconds=2, monotonic=lambda: now[0],
            expected_agent_container_id="a" * 64,
            minimum_last_seen_at="2026-12-09T05:00:01Z")
        self.assertEqual(result["status"], "PASS")
        self.assertEqual(len(result["observations"]), 3)

    def test_device_command_readiness_uses_authorized_read_only_command(self):
        now = [0.0]
        waits = []
        responses = [
            {"status": 503, "body": {"error": {"code": "CAMERA_COMMAND_UNAVAILABLE"}}},
            {"status": 200, "body": {"type": "command_response", "camera_id": "camera-a",
                "command": "get_capabilities", "request_id": "req-a", "success": True,
                "payload": {"device_management": True}}},
        ]

        def wait(seconds):
            waits.append(seconds)
            now[0] += seconds

        result = wait_for_device_command_ready(camera_id="camera-a",
            probe=lambda remaining: responses.pop(0), wait=wait, timeout_seconds=2,
            monotonic=lambda: now[0])
        self.assertEqual(result["status"], "PASS")
        self.assertEqual(result["camera_id"], "camera-a")
        self.assertEqual(len(result["observations"]), 2)
        self.assertEqual(waits, [0.25])

    def test_device_command_readiness_rejects_authorization_and_identity_errors(self):
        for response in (
            {"status": 403, "body": {"error": {"code": "FORBIDDEN"}}},
            {"status": 408, "body": {"error": {"code": "CAMERA_COMMAND_CANCELED"}}},
            {"status": 504, "body": {"error": {"code": "CAMERA_COMMAND_TIMEOUT"}}},
            {"status": 200, "body": {"type": "command_response", "camera_id": "camera-b",
                "command": "get_capabilities", "request_id": "req-b", "success": True, "payload": {}}},
        ):
            with self.subTest(response=response):
                with self.assertRaisesRegex(RuntimeError, "failed closed"):
                    wait_for_device_command_ready(camera_id="camera-a", probe=lambda remaining: response,
                        wait=lambda seconds: None, timeout_seconds=1, monotonic=lambda: 0.0)

        with self.assertRaisesRegex(TimeoutError, "transport deadline"):
            wait_for_device_command_ready(camera_id="camera-a",
                probe=lambda remaining: (_ for _ in ()).throw(TimeoutError("transport deadline")),
                wait=lambda seconds: None, timeout_seconds=1, monotonic=lambda: 0.0)

    def test_device_command_readiness_times_out_only_on_transient_unavailable(self):
        now = [0.0]

        def wait(seconds):
            now[0] += seconds

        with self.assertRaisesRegex(TimeoutError, "did not become ready"):
            wait_for_device_command_ready(camera_id="camera-a",
                probe=lambda remaining: {"status": 503,
                    "body": {"error": {"code": "CAMERA_COMMAND_UNAVAILABLE"}}},
                wait=wait, timeout_seconds=0.5, monotonic=lambda: now[0])

    def _media_inventory_call(self, items, path_map="TM-CAM-9001=odm-agent-9001,TM-CAM-9002=odm-agent-9002"):
        response = mock.MagicMock()
        response.__enter__.return_value.read.return_value = json.dumps({"items": items}).encode()
        environment = {"SIM01_MEDIAMTX_API": "http://mediamtx:9997",
            "SIM01_MEDIAMTX_OBSERVER_USERNAME": "synthetic-observer-username",
            "SIM01_MEDIAMTX_OBSERVER_PASSWORD": "synthetic-observer-password",
            "ODM_CAMERA_MEDIA_PATHS": path_map}
        with mock.patch.dict(os.environ, environment), mock.patch.object(
                provisioner.urllib.request, "urlopen", return_value=response):
            return provisioner.media_inventory()

    def test_h3_host_media_observation_comes_from_task_owned_inventory(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = root / "evidence"
            evidence.mkdir(mode=0o700)
            env_file = root / "runtime.env"
            env_file.write_text("\n".join((
                f"SIM01_ACCEPTANCE_EVIDENCE_DIR='{evidence}'",
                "SIM01_RUN_ID='" + "f" * 32 + "'",
                "SIM01_SOURCE_SHA='" + "a" * 40 + "'",
                "SIM01_SOURCE_FINGERPRINT='" + "b" * 64 + "'",
                "")), encoding="utf-8")
            request = evidence / "request.json"
            completion = evidence / "complete.json"
            request.write_text(json.dumps({"request_id": "c" * 32,
                "action": "observe-agent-a-media-path"}), encoding="utf-8")
            request.chmod(0o600)
            inventory = {"status": "PASS", "paths": {
                "odm-agent-9001": {"ready": False, "publisher": False, "readers": 0},
                "odm-agent-9002": {"ready": False, "publisher": False, "readers": 0}}}
            old_mode = runner.ODM_MODE
            old_observations = list(runner.ODM_HOST_MEDIA_PATH_OBSERVATIONS)
            runner.ODM_MODE = True
            runner.ODM_HOST_MEDIA_PATH_OBSERVATIONS.clear()
            try:
                with mock.patch.object(runner, "verify_owned_resources") as owned, \
                     mock.patch.object(runner, "compose", return_value=subprocess.CompletedProcess(
                         [], 0, json.dumps(inventory), "")) as compose:
                    handled = runner.complete_odm_agent_transition(
                        env_file, "subpilot-test-123", request, completion, None)
                self.assertTrue(handled)
                owned.assert_called_once_with(env_file, "subpilot-test-123", require_complete=False)
                self.assertIn("--media-inventory", compose.call_args.args)
                observed = json.loads(completion.read_text(encoding="utf-8"))
                self.assertEqual(observed["status"], "PASS")
                self.assertEqual(observed["camera_id"], "TM-CAM-9001")
                self.assertEqual(observed["path"], "odm-agent-9001")
                self.assertEqual(observed["run_id"], "f" * 32)
                self.assertEqual(observed["source_sha"], "a" * 40)
                self.assertEqual(runner.ODM_HOST_MEDIA_PATH_OBSERVATIONS, [observed])
            finally:
                runner.ODM_MODE = old_mode
                runner.ODM_HOST_MEDIA_PATH_OBSERVATIONS[:] = old_observations

    def test_agent_signaling_host_observation_shares_one_remaining_deadline(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = root / "evidence"
            evidence.mkdir(mode=0o700)
            env_file = root / "runtime.env"
            env_file.write_text(f"SIM01_ACCEPTANCE_EVIDENCE_DIR='{evidence}'\n", encoding="utf-8")
            request = evidence / "request.json"
            completion = evidence / "complete.json"
            request.write_text(json.dumps({"request_id": "c" * 32,
                "action": "observe-agent-a-signaling", "timeout_seconds": 2.5}), encoding="utf-8")
            request.chmod(0o600)
            container_id = "a" * 64
            inspect = {"Id": container_id, "Config": {"Labels": {
                "com.docker.compose.project": "subpilot-test-123",
                "com.docker.compose.service": "odm-agent-a"}},
                "State": {"Status": "running"}}
            responses = [
                subprocess.CompletedProcess([], 0, container_id + "\n", ""),
                subprocess.CompletedProcess([], 0, json.dumps([inspect]), ""),
            ]
            status = {"camera_id": "TM-CAM-9001", "state": "online",
                "last_seen_at": "2026-12-09T05:00:02Z",
                "stream_state": "ACTIVE"}
            old_mode = runner.ODM_MODE
            runner.ODM_MODE = True
            now = [100.0]
            command_timeouts = []
            compose_timeouts = []

            def observed_command(*args, timeout):
                command_timeouts.append(timeout)
                now[0] += 0.4
                return responses.pop(0)

            def observed_compose(*args, timeout, **kwargs):
                compose_timeouts.append(timeout)
                now[0] += 0.2
                return subprocess.CompletedProcess([], 0, json.dumps(status), "")

            try:
                with mock.patch.object(runner.time, "monotonic", side_effect=lambda: now[0]), \
                     mock.patch.object(runner, "command", side_effect=observed_command) as command, \
                     mock.patch.object(runner, "compose", side_effect=observed_compose) as compose:
                    handled = runner.complete_odm_agent_transition(
                        env_file, "subpilot-test-123", request, completion, None)
                self.assertTrue(handled)
                self.assertEqual(len(command.call_args_list), 2)
                self.assertGreater(command_timeouts[0], command_timeouts[1])
                self.assertGreater(command_timeouts[1], compose_timeouts[0])
                self.assertAlmostEqual(command_timeouts[0], 2.5)
                self.assertAlmostEqual(command_timeouts[1], 2.1)
                self.assertAlmostEqual(compose_timeouts[0], 1.7)
                observed = json.loads(completion.read_text(encoding="utf-8"))
                self.assertEqual(observed["agent_container_id"], container_id)
                self.assertEqual(observed["last_seen_at"], status["last_seen_at"])
                self.assertEqual(observed["camera_state"], "online")
            finally:
                runner.ODM_MODE = old_mode

    def test_agent_restore_failure_records_sanitized_operation_stage(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = root / "evidence"
            evidence.mkdir(mode=0o700)
            agent_env = root / "agent-a.env"
            agent_env.write_text("old-test-value\n", encoding="utf-8")
            env_file = root / "runtime.env"
            env_file.write_text(
                f"SIM01_ACCEPTANCE_EVIDENCE_DIR='{evidence}'\nODM_AGENT_A_ENV_FILE='{agent_env}'\n",
                encoding="utf-8")
            request = evidence / "request.json"
            complete = evidence / "complete.json"
            request.write_text(json.dumps({"request_id": "d" * 32,
                "action": "restore-valid-agent-a"}), encoding="utf-8")
            request.chmod(0o600)
            old_mode = runner.ODM_MODE
            old_diagnostics = list(runner.ODM_RUNTIME_DIAGNOSTICS)
            runner.ODM_MODE = True
            runner.ODM_RUNTIME_DIAGNOSTICS[:] = []
            result = subprocess.CompletedProcess([], 0, "a" * 64 + "\n", "")
            try:
                with mock.patch.object(runner, "command", return_value=result), \
                     mock.patch.object(runner, "verify_owned_resources", return_value=True), \
                     mock.patch.object(runner, "compose", side_effect=[result, RuntimeError("synthetic failure")]):
                    handled = runner.complete_odm_agent_transition(
                        env_file, "subpilot-test-123", request, complete, "synthetic-valid-agent-secret")
                self.assertTrue(handled)
                observed = json.loads(complete.read_text(encoding="utf-8"))
                self.assertEqual(observed["status"], "FAIL")
                self.assertEqual(observed["stage"], "recreate-valid-agent")
                self.assertEqual(observed["error_type"], "RuntimeError")
                self.assertNotIn("synthetic-valid-agent-secret", complete.read_text(encoding="utf-8"))
                self.assertEqual(runner.ODM_RUNTIME_DIAGNOSTICS[-1]["stage"], "recreate-valid-agent")
            finally:
                runner.ODM_MODE = old_mode
                runner.ODM_RUNTIME_DIAGNOSTICS[:] = old_diagnostics

    def test_agent_restore_uses_full_container_ids_for_replacement_identity(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = root / "evidence"
            evidence.mkdir(mode=0o700)
            agent_env = root / "agent-a.env"
            agent_env.write_text("old-test-value\n", encoding="utf-8")
            env_file = root / "runtime.env"
            env_file.write_text(
                f"SIM01_ACCEPTANCE_EVIDENCE_DIR='{evidence}'\nODM_AGENT_A_ENV_FILE='{agent_env}'\n",
                encoding="utf-8")
            request = evidence / "request.json"
            complete = evidence / "complete.json"
            request.write_text(json.dumps({"request_id": "e" * 32,
                "action": "restore-valid-agent-a"}), encoding="utf-8")
            request.chmod(0o600)
            old_mode = runner.ODM_MODE
            old_diagnostics = list(runner.ODM_RUNTIME_DIAGNOSTICS)
            runner.ODM_MODE = True
            runner.ODM_RUNTIME_DIAGNOSTICS[:] = []
            before = "a" * 64
            after = "b" * 64
            commands = [
                subprocess.CompletedProcess([], 0, before + "\n", ""),
                subprocess.CompletedProcess([], 0, after + "\n", ""),
            ]
            try:
                with mock.patch.object(runner, "command", side_effect=commands) as command, \
                     mock.patch.object(runner, "verify_owned_resources", return_value=True), \
                     mock.patch.object(runner, "compose", return_value=subprocess.CompletedProcess([], 0, "", "")):
                    handled = runner.complete_odm_agent_transition(
                        env_file, "subpilot-test-123", request, complete, "synthetic-valid-agent-secret")
                self.assertTrue(handled)
                self.assertEqual(len(command.call_args_list), 2)
                for call in command.call_args_list:
                    self.assertIn("--no-trunc", call.args[0])
                observed = json.loads(complete.read_text(encoding="utf-8"))
                self.assertEqual(observed["status"], "PASS", observed)
                self.assertEqual(observed["agent_container_id"], after)
                self.assertTrue(observed["container_replaced"])
                replacement_started_at = dt.datetime.fromisoformat(observed["replacement_started_at"])
                self.assertIsNotNone(replacement_started_at.tzinfo)
                self.assertEqual(replacement_started_at.utcoffset(), dt.timedelta(0))
            finally:
                runner.ODM_MODE = old_mode
                runner.ODM_RUNTIME_DIAGNOSTICS[:] = old_diagnostics

    def valid_odm_run_summary(self):
        project = "subpilot-summary-123"
        gates = ["Python harness tests", "Go unit tests", "Go race tests", "Go vet",
                 *runner.ODM_MANDATORY_GATES]
        return {
            "source_sha": "a" * 40, "source_dirty": False,
            "project": project, "run_id": project, "error": None,
            "resource_gate": "PASS", "isolation": "PASS",
            "acceptance": {name: "PASS" for name in gates},
            "cleanup": {"status": "PASS", "owned_resources_after": {
                "containers": 0, "networks": 0, "volumes": 0}},
            "resource_snapshots": [{"stats_status": "PASS", "stats": [{"Name": "api"}], "containers": [
                {"service": "camera-platform", "oom_killed": False}]}],
            "cases": [{"exit_code": 0, "structured_result": {"valid": True}}],
        }

    def valid_identity_lifecycle(self, summary):
        bindings = runner.odm_identity_case_bindings(summary["project"])
        cases, raw_cases = [], []
        for case_id in runner.ODM_IDENTITY_LIFECYCLE_CASES:
            target = bindings[case_id]
            raw_case = {"case_id": case_id, "status": "PASS",
                        "target_identity": target,
                        "side_effect_inventory_unchanged": True,
                        "request_window_side_effect_free": True,
                        "http_status": 401, "started_monotonic": 1.0, "ended_monotonic": 2.0}
            if case_id == "ODM3-TC-ID-08":
                raw_case.update({"principal_class": "subscriber", "subscriber_session_active": True,
                                 "tenant_id": "tenant-test-a"})
            if case_id == "ODM3-TC-ID-05":
                raw_case = {"case_id": case_id, "status": "PASS", "observations": [
                    {"status": "PASS", "http_status": 401, "side_effect_inventory_unchanged": True,
                     "request_window_side_effect_free": True, "target_identity": target,
                     "credential_source_device_id": bindings["ODM3-TC-ID-03"]["device_id"]},
                    {"status": "PASS", "http_status": 401, "side_effect_inventory_unchanged": True,
                     "request_window_side_effect_free": True,
                     "target_identity": bindings["ODM3-TC-ID-03"],
                     "credential_source_device_id": target["device_id"]},
                ], "started_monotonic": 1.0, "ended_monotonic": 2.0}
            if case_id in {"ODM3-TC-ID-09", "ODM3-TC-ID-11", "ODM3-TC-ID-13"}:
                raw_case.update({"credential_expired": True, "session_not_created": True,
                                 "peer_continuity_verified": True, "expired_reconnect_denied": True,
                                 "publisher_not_created": True, "old_credential_rejected": True})
            for key, fields in {
                "ODM3-TC-ID-01": {"authenticated_wss": True, "session_generation": 1,
                                   "identity_binding_verified": True},
                "ODM3-TC-ID-04": {"identity_mismatch_denied": True, "ownership_unchanged": True,
                                   "no_session_created": True},
                "ODM3-TC-ID-06": {"claim_replay_denied": True, "ticket_replay_denied": True,
                                   "session_generation_unchanged": True, "session_generation": 1},
                "ODM3-TC-ID-10": {"active_expiry_enforced": True, "command_denied_after_expiry": True,
                                   "media_stopped_after_expiry": True, "credential_version": 1,
                                   "command_http_status": 401, "decoded_frames_after_expiry": 0},
                "ODM3-TC-ID-12": {"new_credential_accepted": True, "old_session_invalidated": True,
                                   "peer_continuity_verified": True, "old_credential_version": 1,
                                   "credential_version": 2, "active_session_generation": 1},
                "ODM3-TC-ID-14": {"barrier_order": "reconnect-read-before-rotation-commit",
                                   "current_version_only_accepted": True, "peer_continuity_verified": True,
                                   "ticket_version": 1, "credential_version": 2},
            }.get(case_id, {}).items():
                raw_case[key] = fields
            if case_id == "ODM3-TC-ID-07":
                raw_case = {"case_id": case_id, "status": "PASS", "observations": [
                    {"status": "PASS", "http_status": 400,
                     "side_effect_inventory_unchanged": True, "request_window_side_effect_free": True,
                     "target_identity": target}
                    for _ in range(4)], "started_monotonic": 1.0, "ended_monotonic": 2.0}
            raw_cases.append(raw_case)
            observed_outcome, _ = runner.evaluate_identity_lifecycle_case(case_id, raw_case)
            cases.append({
                "case_id": case_id, "status": "PASS", "source_sha": summary["source_sha"],
                "source_fingerprint": summary.get("source_fingerprint"), "run_id": summary["run_id"],
                "project": summary["project"], "device_id": target["device_id"],
                "camera_id": target["camera_id"], "started_monotonic": 1.0,
                "ended_monotonic": 2.0, "activation_observed": True,
                "expected_outcome": runner.IDENTITY_CASE_EXPECTED_OUTCOMES[case_id],
                "observed_outcome": observed_outcome,
                "unexpected_side_effects": 0, "unaffected_peer_status": "PASS",
                "cleanup_status": "PASS", "evidence_sha256": hashlib.sha256(
                    json.dumps(raw_case, sort_keys=True, separators=(",", ":")).encode()).hexdigest(),
            })
        bundle = {"schema_version": "1.0.0", "source_sha": summary["source_sha"],
                "source_fingerprint": summary.get("source_fingerprint"), "run_id": summary["run_id"],
                "project": summary["project"], "cases": cases}
        return bundle, raw_cases

    def test_odm_host_run_aggregation_rejects_incomplete_or_dirty_evidence(self):
        required = ["Python harness tests", "Go unit tests", "Go race tests", "Go vet",
                    *runner.ODM_MANDATORY_GATES]
        baseline = self.valid_odm_run_summary()
        baseline["identity_lifecycle"], _ = self.valid_identity_lifecycle(baseline)
        result = runner.evaluate_odm_run_summary(baseline, expected_source_sha="a" * 40,
            expected_project=baseline["project"], required_gates=required,
            expected_identity_case_ids=runner.ODM_IDENTITY_LIFECYCLE_CASES,
            expected_identity_map=runner.odm_identity_case_bindings(baseline["project"]))
        self.assertNotEqual(result["status"], "PASS", result["errors"])
        mutations = {
            "skipped-required-gate": lambda summary: summary["acceptance"].update({"Go race tests": "SKIPPED"}),
            "runner-exception": lambda summary: summary.update({"error": "RuntimeError"}),
            "dirty-source": lambda summary: summary.update({"source_dirty": True}),
            "stale-run": lambda summary: summary.update({"run_id": "old-project"}),
            "wrong-source": lambda summary: summary.update({"source_sha": "b" * 40}),
            "leaked-container": lambda summary: summary["cleanup"]["owned_resources_after"].update({"containers": 1}),
            "missing-resource-evidence": lambda summary: summary.update({"resource_snapshots": []}),
            "empty-resource-sample": lambda summary: summary["resource_snapshots"][0].update({"stats": []}),
            "later-partial-resource-sample": lambda summary: summary["resource_snapshots"].append(
                {"stats_status": "PARTIAL", "stats": [], "containers": []}),
            "oom-killed": lambda summary: summary["resource_snapshots"][0]["containers"][0].update({"oom_killed": True}),
            "missing-browser-evidence": lambda summary: summary["cases"][0].update({"structured_result": {"valid": False}}),
        }
        for scenario, mutate in mutations.items():
            with self.subTest(scenario=scenario):
                summary = self.valid_odm_run_summary()
                summary["identity_lifecycle"], _ = self.valid_identity_lifecycle(summary)
                mutate(summary)
                result = runner.evaluate_odm_run_summary(summary,
                    expected_source_sha="a" * 40, expected_project=summary["project"],
                    required_gates=required,
                    expected_identity_case_ids=runner.ODM_IDENTITY_LIFECYCLE_CASES,
                    expected_identity_map=runner.odm_identity_case_bindings(summary["project"]))
                self.assertNotEqual(result["status"], "PASS", result)

    def test_identity_lifecycle_requires_exact_host_bound_case_inventory_and_side_effect_accounting(self):
        summary = self.valid_odm_run_summary()
        required = ["ODM credential lifecycle and revocation"]
        expected = runner.ODM_IDENTITY_LIFECYCLE_CASES
        bindings = runner.odm_identity_case_bindings(summary["project"])
        bundle, raw_cases = self.valid_identity_lifecycle(summary)
        errors = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertEqual(errors, [])
        raw_cases.reverse()
        reordered_raw = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertEqual(reordered_raw, [])
        raw_cases.reverse()
        cases = bundle["cases"]
        original_start, original_end = cases[1]["started_monotonic"], cases[1]["ended_monotonic"]
        cases[1]["started_monotonic"], cases[1]["ended_monotonic"] = 0.0, 0.0
        empty_interval = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(any("interval" in error or "timing" in error for error in empty_interval), empty_interval)
        cases[1]["started_monotonic"], cases[1]["ended_monotonic"] = original_start, original_end
        # A self-declared PASS with a digest-consistent but contradictory HTTP
        # outcome remains rejected by the actual evaluator.
        raw_cases[1]["http_status"] = 201
        bundle["cases"][1]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[1], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        contradictory = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(any("case-specific outcome" in error for error in contradictory), contradictory)
        raw_cases[1]["http_status"] = 401
        bundle["cases"][1]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[1], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        raw_cases[1]["target_identity"] = {"device_id": "wrong-device", "camera_id": "wrong-camera"}
        bundle["cases"][1]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[1], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        wrong_target = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(any("raw observation target" in error for error in wrong_target), wrong_target)
        raw_cases[1]["target_identity"] = bindings["ODM3-TC-ID-02"]
        bundle["cases"][1]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[1], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        swapped = raw_cases[4]["observations"]
        original_source = swapped[0]["credential_source_device_id"]
        swapped[0]["credential_source_device_id"] = "unexpected-device"
        bundle["cases"][4]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[4], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        wrong_credential_source = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(any("swapped-credential source" in error
                            for error in wrong_credential_source), wrong_credential_source)
        swapped[0]["credential_source_device_id"] = original_source
        bundle["cases"][4]["evidence_sha256"] = hashlib.sha256(
            json.dumps(raw_cases[4], sort_keys=True, separators=(",", ":")).encode()).hexdigest()
        # A transient ticket/row/audit effect that disappears before the final snapshot
        # is still represented by the request-window side-effect count.
        cases = bundle["cases"]
        cases[1]["unexpected_side_effects"] = 1
        denied = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(denied)
        cases[1]["unexpected_side_effects"] = 0
        cases.pop()
        incomplete = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected, expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map=bindings,
            raw_case_evidence=raw_cases)
        self.assertTrue(incomplete)
        shortened = runner.evaluate_identity_lifecycle_bundle(bundle,
            expected_case_ids=expected[:-1], expected_source_sha=summary["source_sha"],
            expected_source_fingerprint=None, expected_run_id=None,
            expected_project=summary["project"], expected_identity_map={key: bindings[key] for key in expected[:-1]},
            raw_case_evidence=raw_cases[:-1])
        self.assertTrue(shortened)
        aggregate = runner.evaluate_odm_run_summary(summary, expected_source_sha=summary["source_sha"],
            expected_project=summary["project"], required_gates=required,
            expected_identity_case_ids=expected, expected_identity_map=bindings)
        self.assertNotEqual(aggregate["status"], "PASS")

    def test_identity_probe_results_are_registered_and_bound_by_the_host_runner(self):
        project, run_id = "subpilot-20261209-abc12345", "d" * 32
        raw = {"schema_version": "1.0.0", "results": [
            {"case_id": case_id, "status": "BLOCKED", "reason": "observer unavailable"}
            for case_id in runner.ODM_IDENTITY_LIFECYCLE_CASES
        ]}
        bundle = runner.bind_identity_lifecycle_results(raw, project=project, run_id=run_id,
            source_sha="a" * 40, source_fingerprint="b" * 64)
        self.assertEqual([item["case_id"] for item in bundle["cases"]], runner.ODM_IDENTITY_LIFECYCLE_CASES)
        self.assertTrue(all(item["status"] == "BLOCKED" for item in bundle["cases"]))
        self.assertTrue(all(item["source_sha"] == "a" * 40 and item["run_id"] == run_id
                            and item["project"] == project for item in bundle["cases"]))
        self.assertNotIn("device-secret", json.dumps(bundle).lower())
        self.assertNotIn("claim-secret", json.dumps(bundle).lower())
        raw["results"].append(dict(raw["results"][0]))
        with self.assertRaises(ValueError):
            runner.bind_identity_lifecycle_results(raw, project=project, run_id=run_id,
                source_sha="a" * 40, source_fingerprint="b" * 64)

    def test_identity_probe_temporary_ids_are_host_derivable_and_case_bound(self):
        project = "subpilot-20261210-abc12345"
        first = runner.odm_identity_case_bindings(project)
        second = runner.odm_identity_case_bindings(project)
        self.assertEqual(first, second)
        self.assertEqual(first["ODM3-TC-ID-09"], first["ODM3-TC-ID-11"])
        self.assertEqual(first["ODM3-TC-ID-12"], first["ODM3-TC-ID-13"])
        self.assertNotEqual(first["ODM3-TC-ID-09"], first["ODM3-TC-ID-12"])
        suffix = hashlib.sha256((project + "-identity-probes").encode()).hexdigest()[:12]
        self.assertEqual(first["ODM3-TC-ID-09"], {
            "device_id": "odm3-exp-" + suffix,
            "camera_id": "odm3-exp-cam-" + suffix,
        })
        self.assertEqual(first["ODM3-TC-ID-12"], {
            "device_id": "odm3-rot-" + suffix,
            "camera_id": "odm3-rot-cam-" + suffix,
        })

    def test_identity_case_verifier_rejects_malformed_required_boolean_and_order_evidence(self):
        summary = self.valid_odm_run_summary()
        _bundle, raw_cases = self.valid_identity_lifecycle(summary)
        by_id = {item["case_id"]: item for item in raw_cases}
        for case_id, field in (
            ("ODM3-TC-ID-10", "active_expiry_enforced"),
            ("ODM3-TC-ID-10", "command_denied_after_expiry"),
            ("ODM3-TC-ID-10", "media_stopped_after_expiry"),
            ("ODM3-TC-ID-12", "old_session_invalidated"),
            ("ODM3-TC-ID-14", "current_version_only_accepted"),
        ):
            with self.subTest(case_id=case_id, field=field):
                original = by_id[case_id][field]
                for malformed in ("false", "observed", 1, [], {}):
                    by_id[case_id][field] = malformed
                    _outcome, satisfied = runner.evaluate_identity_lifecycle_case(case_id, by_id[case_id])
                    self.assertFalse(satisfied, (case_id, field, malformed))
                by_id[case_id][field] = original
        original_order = by_id["ODM3-TC-ID-14"]["barrier_order"]
        by_id["ODM3-TC-ID-14"]["barrier_order"] = "arbitrary-nonempty-value"
        self.assertFalse(runner.evaluate_identity_lifecycle_case(
            "ODM3-TC-ID-14", by_id["ODM3-TC-ID-14"])[1])
        by_id["ODM3-TC-ID-14"]["barrier_order"] = original_order

    def test_malformed_identity_observation_fails_through_final_aggregate_evaluator(self):
        summary = self.valid_odm_run_summary()
        summary["run_id"] = "d" * 32
        summary["source_fingerprint"] = "b" * 64
        summary["cleanup"]["owned_resources_after"].update({
            "agent_processes": 0, "media_readers": 0, "media_publishers": 0})
        summary["cleanup"]["media_inventory"] = {"status": "PASS", "paths": {
            "odm-agent-a": {"ready": False, "readers": 0, "publisher": False}}}
        bundle, raw_cases = self.valid_identity_lifecycle(summary)
        summary["identity_lifecycle"] = bundle
        summary["harness_integrity"] = {"status": "PASS", "fixture_ids": sorted(
            runner.load_integrity_schema()["harness_negative_fixtures"])}
        required = ["Python harness tests", "Go unit tests", "Go race tests", "Go vet",
                    *runner.ODM_MANDATORY_GATES]

        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            root.chmod(0o700)
            identity_artifact = {"schema_version": "1.0.0", "results": raw_cases}
            files = {
                "host-summary": ("host-summary.json", json.dumps({"evidence": "synthetic"})),
                "browser-result": ("browser-result.json", json.dumps({"status": "PASS"})),
                "source-provenance": ("source-provenance.json", json.dumps({
                    "source_sha": summary["source_sha"],
                    "source_fingerprint": summary["source_fingerprint"]})),
                "cleanup-record": ("cleanup-record.json", json.dumps(summary["cleanup"])),
                "identity-lifecycle-results": ("identity-lifecycle-results.json",
                    json.dumps(identity_artifact, sort_keys=True, allow_nan=False)),
            }
            def evaluate():
                for filename, contents in files.values():
                    (root / filename).write_text(contents, encoding="utf-8")
                summary["artifacts"] = runner.build_artifact_manifest(root, "odm-acceptance-full",
                    run_id=summary["run_id"], source_sha=summary["source_sha"],
                    source_fingerprint=summary["source_fingerprint"], project=summary["project"],
                    files_by_id={key: value[0] for key, value in files.items()})
                return runner.evaluate_odm_run_summary(summary,
                    expected_source_sha=summary["source_sha"], expected_project=summary["project"],
                    required_gates=required, artifact_root=root,
                    expected_run_id=summary["run_id"],
                    expected_source_fingerprint=summary["source_fingerprint"],
                    expected_media_paths=["odm-agent-a"],
                    expected_identity_case_ids=runner.ODM_IDENTITY_LIFECYCLE_CASES,
                    expected_identity_map=runner.odm_identity_case_bindings(summary["project"]))

            self.assertEqual(evaluate()["status"], "PASS")
            target_id = "ODM3-TC-ID-10"
            raw_case = next(item for item in raw_cases if item["case_id"] == target_id)
            raw_case["active_expiry_enforced"] = "false"
            index = runner.ODM_IDENTITY_LIFECYCLE_CASES.index(target_id)
            case = bundle["cases"][index]
            case["evidence_sha256"] = hashlib.sha256(json.dumps(
                raw_case, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
            case["observed_outcome"], _ = runner.evaluate_identity_lifecycle_case(target_id, raw_case)
            verdict = evaluate()
            self.assertNotEqual(verdict["status"], "PASS")
            self.assertTrue(any("case-specific outcome" in error
                                or "independent lifecycle acceptance predicate" in error
                                for error in verdict["errors"]), verdict)

    def test_odm_runner_fails_closed_when_any_mandatory_gate_is_unverified(self):
        matrix = {gate: "PASS" for gate in runner.ODM_MANDATORY_GATES}
        self.assertEqual(runner.missing_odm_mandatory_gates(matrix), [])
        matrix["ODM credential lifecycle and revocation"] = "BLOCKED"
        self.assertEqual(runner.missing_odm_mandatory_gates(matrix), ["ODM credential lifecycle and revocation"])

    def test_odm_smoke_is_separate_and_never_promotes_deferred_gates(self):
        matrix = {name: "PASS" for name in (
            "Python harness tests", "Go unit tests", "Go race tests", "Go vet",
            "ODM enrollment ordering", "Authentik login", "Owned camera listing", "ODM cross-tenant authorization",
            "ODM two-feed identity and decoded playback", "Two media renewals",
            "Five stop/restart cycles per viewer", "Logout revocation", "No leaked MediaMTX readers",
            "ODM structured browser result integrity",
        )}
        verdict = runner.evaluate_odm_smoke(matrix, run_error=None, isolation_verified=True)
        self.assertEqual(verdict["status"], "PASS")
        self.assertEqual(verdict["full_qualification"], "DEFERRED")
        self.assertEqual(verdict["deferred_gates"], runner.missing_odm_mandatory_gates(matrix))
        self.assertTrue(all(matrix.get(gate) is None for gate in verdict["deferred_gates"]))
        self.assertEqual(runner.evaluate_odm_smoke(matrix, run_error="failed", isolation_verified=True)["status"], "FAIL")
        matrix["Go race tests"] = "BLOCKED"
        self.assertEqual(runner.evaluate_odm_smoke(matrix, run_error=None, isolation_verified=True)["status"], "FAIL")

    def test_odm_modes_reject_skip_unit_before_environment_setup(self):
        with mock.patch.object(sys, "argv", [str(RUNNER), "--odm-two-agent", "--odm-smoke-only", "--skip-unit"]):
            with self.assertRaises(SystemExit) as raised:
                runner.main()
        self.assertEqual(raised.exception.code, 2)

    def test_runtime_snapshot_skips_exited_container_for_docker_stats(self):
        project = "subpilot-test"
        exited_id, running_id = "a" * 64, "b" * 64
        inspected = [
            {"Id": exited_id, "Name": "/agent-a", "Config": {"Labels": {"com.docker.compose.project": project,
                "com.docker.compose.service": "agent-a"}},
             "State": {"Status": "exited", "Running": False, "ExitCode": 1,
                       "OOMKilled": False, "RestartCount": 0}},
            {"Id": running_id, "Name": "/agent-b", "Config": {"Labels": {"com.docker.compose.project": project,
                "com.docker.compose.service": "agent-b"}},
             "State": {"Status": "running", "Running": True, "ExitCode": 0,
                       "OOMKilled": False, "RestartCount": 0}},
        ]
        invocations = []

        def fake_command(argv, **kwargs):
            invocations.append(argv)
            if argv[1] == "ps":
                return mock.Mock(returncode=0, stdout=f"{exited_id}\n{running_id}\n", stderr="")
            if argv[1] == "inspect":
                return mock.Mock(returncode=0, stdout=json.dumps(inspected), stderr="")
            if argv[1] == "stats":
                self.assertEqual(argv[-1], running_id)
                return mock.Mock(returncode=0, stdout=json.dumps({"Name": "agent-b", "CPUPerc": "1%",
                    "MemUsage": "10MiB / 512MiB", "MemPerc": "2%", "PIDs": "3"}) + "\n", stderr="")
            self.fail(f"unexpected Docker command: {argv[1]}")

        with mock.patch.object(runner, "command", side_effect=fake_command):
            snapshot = runner.snapshot_project_runtime(project)
        self.assertEqual(snapshot["stats_status"], "PASS")
        self.assertEqual([item["service"] for item in snapshot["containers"]], ["agent-a", "agent-b"])
        self.assertEqual([item["Name"] for item in snapshot["stats"]], ["agent-b"])
        stats_invocation = next(call for call in invocations if call[1] == "stats")
        self.assertNotIn(exited_id, stats_invocation)

    def test_runtime_snapshot_marks_empty_stats_output_partial(self):
        project = "subpilot-test"
        container_id = "c" * 64
        inspected = [{"Id": container_id, "Name": "/agent-a",
            "Config": {"Labels": {"com.docker.compose.project": project,
                                    "com.docker.compose.service": "agent-a"}},
            "State": {"Status": "running", "Running": True, "ExitCode": 0,
                      "OOMKilled": False}}]

        def fake_command(argv, **kwargs):
            if argv[1] == "ps":
                return mock.Mock(returncode=0, stdout=container_id + "\n", stderr="")
            if argv[1] == "inspect":
                return mock.Mock(returncode=0, stdout=json.dumps(inspected), stderr="")
            if argv[1] == "stats":
                return mock.Mock(returncode=0, stdout="", stderr="")
            self.fail(f"unexpected Docker command: {argv[1]}")

        with mock.patch.object(runner, "command", side_effect=fake_command):
            snapshot = runner.snapshot_project_runtime(project)
        self.assertEqual(snapshot["stats_status"], "PARTIAL")
        self.assertFalse(snapshot["stats"])

    def test_kill_and_reap_bounds_post_kill_wait(self):
        child = mock.Mock()
        child.poll.return_value = None
        child.wait.side_effect = [subprocess.TimeoutExpired("child", 15),
                                  subprocess.TimeoutExpired("child", 15)]
        with self.assertRaisesRegex(TimeoutError, "did not exit within 15 seconds after kill"):
            runner._kill_and_reap(child)
        self.assertEqual(child.wait.call_count, 2)
        self.assertEqual(child.kill.call_count, 2)

    def test_browser_failure_diagnostics_survive_child_reap_timeout(self):
        with tempfile.TemporaryDirectory() as directory:
            output_path = Path(directory) / "browser.log"
            output_path.write_text("sanitized browser failure marker\n")
            output_file = output_path.open("a", encoding="utf-8")
            child = mock.Mock()
            child.returncode = None
            child.wait.side_effect = [subprocess.TimeoutExpired("child", 15),
                                      subprocess.TimeoutExpired("child", 15)]
            original_mode = runner.ODM_MODE
            runner.ODM_MODE = True
            runner.ODM_RUNTIME_DIAGNOSTICS.clear()
            try:
                with mock.patch.object(runner, "sanitized_test_diagnostics",
                                       return_value="sanitized browser failure marker"):
                    runner._finalize_browser_failure(
                        child, output_file, output_path, "browser-case", Path(directory) / "env")
            finally:
                runner.ODM_MODE = original_mode
            self.assertEqual(len(runner.ODM_RUNTIME_DIAGNOSTICS), 1)
            self.assertEqual(runner.ODM_RUNTIME_DIAGNOSTICS[0]["diagnostics"],
                             "sanitized browser failure marker")
            self.assertEqual(runner.ODM_RUNTIME_DIAGNOSTICS[0]["reap_error"], "TimeoutError")
            self.assertTrue(output_file.closed)

    def test_odm_browser_result_exit_zero_with_structured_fail_never_passes_criteria(self):
        result = valid_odm_browser_result()
        result["status"] = "FAIL"
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            criteria = ["ODM two-feed identity and decoded playback", "No leaked MediaMTX readers"]
            matrix = {name: "PASS" for name in criteria}
            validation = runner.apply_odm_browser_result(
                matrix, criteria, path, expected_project=result["project"],
                expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES, expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET, expected_media_path="odm-agent-9001", host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
        self.assertFalse(validation["valid"])
        self.assertEqual(validation["status"], "FAIL")
        self.assertTrue(all(matrix[name] != "PASS" for name in criteria))
        self.assertEqual(matrix["ODM structured browser result integrity"], "FAIL")

    def test_odm_browser_result_cleanup_failure_never_passes_criteria(self):
        result = valid_odm_browser_result()
        result["cleanup"] = {"status": "FAIL", "readers_removed": False}
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            criteria = ["No leaked MediaMTX readers"]
            matrix = {criteria[0]: "PASS"}
            validation = runner.apply_odm_browser_result(
                matrix, criteria, path, expected_project=result["project"],
                expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES, expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET, expected_media_path="odm-agent-9001", host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
        self.assertFalse(validation["valid"])
        self.assertEqual(validation["status"], "FAIL")
        self.assertEqual(matrix[criteria[0]], "BLOCKED")
        self.assertEqual(matrix["ODM structured browser result integrity"], "FAIL")

    def test_odm_browser_result_missing_file_is_blocked_and_cannot_pass(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "missing.json"
            criteria = ["ODM two-feed identity and decoded playback"]
            matrix = {criteria[0]: "PASS"}
            validation = runner.apply_odm_browser_result(
                matrix, criteria, path, expected_project="subpilot-test-123",
                expected_source_sha="a" * 40, browser_exit_code=0)
        self.assertFalse(validation["valid"])
        self.assertEqual(validation["status"], "BLOCKED")
        self.assertEqual(matrix[criteria[0]], "BLOCKED")
        self.assertEqual(matrix["ODM structured browser result integrity"], "BLOCKED")

    def test_odm_browser_result_duplicate_or_missing_required_case_is_blocked(self):
        for mutation in ("duplicate", "missing"):
            with self.subTest(mutation=mutation), tempfile.TemporaryDirectory() as directory:
                result = valid_odm_browser_result()
                if mutation == "duplicate":
                    result["cases"].append(dict(result["cases"][0]))
                else:
                    result["cases"].pop()
                path = Path(directory) / "odm-browser-result.json"
                path.write_text(json.dumps(result))
                criteria = ["ODM two-feed identity and decoded playback"]
                matrix = {criteria[0]: "PASS"}
                validation = runner.apply_odm_browser_result(
                    matrix, criteria, path, expected_project=result["project"],
                    expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES, expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET, expected_media_path="odm-agent-9001", host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
                self.assertFalse(validation["valid"])
                self.assertEqual(validation["status"], "BLOCKED")
                self.assertEqual(matrix[criteria[0]], "BLOCKED")

    def test_odm_browser_result_unexpected_failed_case_prevents_aggregate_pass(self):
        result = valid_odm_browser_result()
        result["cases"].append({"id": "ODM-ACC-TC-EXTRA", "status": "FAIL"})
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            criteria = ["ODM two-feed identity and decoded playback"]
            matrix = {criteria[0]: "BLOCKED"}
            validation = runner.apply_odm_browser_result(
                matrix, criteria, path, expected_project=result["project"],
                expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES, expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET, expected_media_path="odm-agent-9001", host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
        self.assertFalse(validation["valid"])
        self.assertEqual(validation["status"], "FAIL")
        self.assertEqual(matrix[criteria[0]], "BLOCKED")

    def test_odm_browser_result_valid_semantics_are_required_before_pass(self):
        result = valid_odm_browser_result()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            criteria = ["ODM two-feed identity and decoded playback", "No leaked MediaMTX readers"]
            matrix = {name: "BLOCKED" for name in criteria}
            validation = runner.apply_odm_browser_result(
                matrix, criteria, path, expected_project=result["project"],
                expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES, expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET, expected_media_path="odm-agent-9001", host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
        self.assertTrue(validation["valid"])
        self.assertEqual(validation["status"], "PASS")
        self.assertTrue(all(matrix[name] == "PASS" for name in criteria))
        self.assertEqual(matrix["ODM structured browser result integrity"], "PASS")

    def test_odm_browser_production_evaluator_rejects_broken_media_and_security_observations(self):
        mutations = {
            "no-start": lambda result: result["cases"].remove(next(c for c in result["cases"] if c["id"] == "ODM-ACC-TC-007")),
            "frozen-feed": lambda result: result["cases"][-3].update({"content_changed": [False, False]}),
            "identical-feeds": lambda result: result["cases"][3]["observations"][1].update(
                {"content_fingerprint": result["cases"][3]["observations"][0]["content_fingerprint"]}),
            "wrong-camera": lambda result: result["cases"][3]["observations"][0].update({"camera_id": "camera-b"}),
            "cross-tenant-allow": lambda result: result["authorization_denials"][0].update({"grant_status": 200}),
            "cross-tenant-misbound-denial": lambda result: result["authorization_denials"][0].update({"other_subscriber_id": "subscriber-a"}),
            "ineffective-revocation": lambda result: result["subscribers"][0]["logout_revocation"].update({"session_status": 200}),
            "leaked-reader": lambda result: result["cleanup"].update({"readers_removed": False}),
            "missing-case-source-sha": lambda result: result["cases"][0].pop("source_sha"),
            "partial-cycle": lambda result: result["subscribers"][0]["restart_rounds"].pop(),
            "skipped-case": lambda result: result["cases"][0].update({"status": "SKIPPED"}),
        }
        for scenario, mutate in mutations.items():
            with self.subTest(scenario=scenario), tempfile.TemporaryDirectory() as directory:
                result = valid_odm_browser_result()
                mutate(result)
                path = Path(directory) / "odm-browser-result.json"
                path.write_text(json.dumps(result))
                validation = runner.validate_odm_browser_result(
                    path, expected_project=result["project"], expected_source_sha=result["source_sha"],
                    expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                    expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                    expected_media_path="odm-agent-9001",
                    host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                    browser_exit_code=0)
                self.assertFalse(validation["valid"], validation)
                self.assertNotEqual(validation["status"], "PASS")

    def test_odm_browser_result_rejects_process_failure_and_wrong_source(self):
        result = valid_odm_browser_result()
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            process_failure = runner.validate_odm_browser_result(
                path, expected_project=result["project"], expected_source_sha=result["source_sha"],
                expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                browser_exit_code=1)
            wrong_source = runner.validate_odm_browser_result(
                path, expected_project=result["project"], expected_source_sha="c" * 40, expected_source_fingerprint=result["source_fingerprint"],
                expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION, browser_exit_code=0)
        self.assertEqual(process_failure["status"], "FAIL")
        self.assertFalse(process_failure["valid"])
        self.assertEqual(wrong_source["status"], "BLOCKED")
        self.assertFalse(wrong_source["valid"])

    def test_odm_browser_result_binds_task_and_specifications_to_host_expectations(self):
        mutations = [
            (lambda item: item.pop("task_id"), "task or specification metadata"),
            (lambda item: item.update({"task_id": "NEX-ODM-OTHER"}), "task or specification metadata"),
            (lambda item: item.pop("specification_version"), "task or specification metadata"),
            (lambda item: item.update({"specification": "NEX-ODM-OTHER-SPEC"}), "task or specification metadata"),
            (lambda item: item.update({"harness_specification_version": "9.9.9"}), "task or specification metadata"),
            (lambda item: next(case for case in item["cases"] if case["id"] == "ODM-ACC-TC-002")["events"].reverse(), "event"),
            (lambda item: next(case for case in item["cases"] if case["id"] == "ODM-ACC-TC-002")["events"][2].update({"elapsed_seconds": 0.5}), "elapsed times"),
        ]
        for mutate, reason in mutations:
            with self.subTest(mutation=mutate), tempfile.TemporaryDirectory() as directory:
                result = valid_odm_browser_result()
                mutate(result)
                path = Path(directory) / "browser-result.json"
                path.write_text(json.dumps(result), encoding="utf-8")
                criteria = ["No leaked MediaMTX readers"]
                matrix = {criteria[0]: "PASS"}
                validation = runner.apply_odm_browser_result(
                    matrix, criteria, path, expected_project=result["project"],
                    expected_source_sha=result["source_sha"],
                    expected_source_fingerprint=result["source_fingerprint"],
                    expected_run_id=result["run_id"],
                    expected_identities=EXPECTED_ODM_IDENTITIES,
                    expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                    expected_media_path="odm-agent-9001",
                    host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                    browser_exit_code=0)
                self.assertFalse(validation["valid"], validation)
                self.assertNotEqual(matrix[criteria[0]], "PASS")
                self.assertIn(reason, validation["reason"])

    def test_h3_003_host_target_and_independent_media_inventory_are_enforced(self):
        mutations = [
            ("signaling-before", lambda browser, host: next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002").update({"signaling_camera_id_before": "camera-b"}), False),
            ("signaling-after", lambda browser, host: next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002").update({"signaling_camera_id_after": "camera-b"}), False),
            ("owner-issued", lambda browser, host: next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002")["events"][2].update({"camera_id": "camera-b"}), False),
            ("owner-returned", lambda browser, host: next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002")["events"][3].update({"camera_id": "camera-b"}), False),
            ("child-media-path", lambda browser, host: next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002").update({"media_path_camera_id": "camera-b"}), False),
            ("host-media-path", lambda browser, host: host.update({"camera_id": "camera-b"}), True),
            ("host-media-source", lambda browser, host: host.update({"run_id": "0" * 32}), True),
        ]
        for label, mutate, host_mutation in mutations:
            with self.subTest(binding=label), tempfile.TemporaryDirectory() as directory:
                result = valid_odm_browser_result()
                host_observation = expected_odm_host_media_observation(result)
                mutate(result, host_observation)
                path = Path(directory) / "browser-result.json"
                path.write_text(json.dumps(result), encoding="utf-8")
                criteria = ["No leaked MediaMTX readers"]
                matrix = {criteria[0]: "PASS"}
                validation = runner.apply_odm_browser_result(
                    matrix, criteria, path, expected_project=result["project"],
                    expected_source_sha=result["source_sha"],
                    expected_source_fingerprint=result["source_fingerprint"],
                    expected_run_id=result["run_id"],
                    expected_identities=EXPECTED_ODM_IDENTITIES,
                    expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                    expected_media_path="odm-agent-9001",
                    host_media_path_observation=host_observation,
                    browser_exit_code=0)
                self.assertFalse(validation["valid"], validation)
                self.assertNotEqual(matrix[criteria[0]], "PASS")
                self.assertTrue(any("host-pinned target" in error
                                    or "host media path" in error
                                    for error in validation["errors"]), validation)

    def test_invalid_enrollment_may_fail_closed_before_signaling(self):
        result = valid_odm_browser_result()
        case = next(item for item in result["cases"] if item["id"] == "ODM-ACC-TC-002")
        case.update({"agent_container_status_after_observation": "exited",
                     "signaling_state_before_owner_command": "offline",
                     "signaling_state_after_observation": "offline"})
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            validation = runner.validate_odm_browser_result(
                path, expected_project=result["project"], expected_source_sha=result["source_sha"],
                expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                browser_exit_code=0)
        self.assertTrue(validation["valid"], validation)

    def test_invalid_enrollment_rejects_authenticated_signaling_state(self):
        result = valid_odm_browser_result()
        case = next(item for item in result["cases"] if item["id"] == "ODM-ACC-TC-002")
        case["signaling_state_before_owner_command"] = "online"
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            validation = runner.validate_odm_browser_result(
                path, expected_project=result["project"], expected_source_sha=result["source_sha"],
                expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                browser_exit_code=0)
        self.assertFalse(validation["valid"])
        self.assertIn("invalid-enrollment publication-denial evidence is incomplete", validation["reason"])

    def test_foreign_whep_grant_denial_is_bound_to_opposite_identity_and_camera(self):
        for key, value in (("subscriber_id", "subpilot-06"),
                           ("camera_id", "TM-CAM-9002"),
                           ("grant_owner_subscriber_id", "subpilot-05")):
            with self.subTest(field=key):
                result = valid_odm_browser_result()
                result["cross_grant_whep_denials"][0][key] = value
                with tempfile.TemporaryDirectory() as directory:
                    path = Path(directory) / "odm-browser-result.json"
                    path.write_text(json.dumps(result))
                    validation = runner.validate_odm_browser_result(
                        path, expected_project=result["project"], expected_source_sha=result["source_sha"],
                        expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"],
                        expected_identities=EXPECTED_ODM_IDENTITIES,
                        expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                        expected_media_path="odm-agent-9001",
                        host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
                        browser_exit_code=0)
                self.assertFalse(validation["valid"])
                self.assertIn("cross-tenant WHEP denial evidence is not bound", validation["reason"])

    def test_odm_browser_result_rejects_duplicate_subscriber_identity(self):
        result = valid_odm_browser_result()
        result["subscribers"][1]["subscriber_id"] = result["subscribers"][0]["subscriber_id"]
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "odm-browser-result.json"
            path.write_text(json.dumps(result))
            validation = runner.validate_odm_browser_result(
                path, expected_project=result["project"], expected_source_sha=result["source_sha"], expected_source_fingerprint=result["source_fingerprint"], expected_run_id=result["run_id"], expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=EXPECTED_ODM_HOST_MEDIA_OBSERVATION)
        self.assertFalse(validation["valid"])
        self.assertEqual(validation["status"], "BLOCKED")

    def test_device_credentials_are_mounted_only_into_the_provisioner(self):
        base = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        browser = base.split("  acceptance-browser:\n", 1)[1].split("\n  camera-platform:\n", 1)[0]
        provisioner = base.split("  acceptance-provisioner:\n", 1)[1].split("\nnetworks:\n", 1)[0]
        self.assertNotIn("DEVICE_CREDENTIALS_FILE", browser)
        self.assertNotIn("device-credentials", browser)
        self.assertIn("SIM01_ACCEPTANCE_CREDENTIALS_DIR", provisioner)
        self.assertIn("/device-credentials/device-credentials.json", provisioner)
        overlay = (ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml").read_text()
        browser_overlay = overlay.split("  acceptance-browser:\n", 1)[1].split("\n  acceptance-provisioner:\n", 1)[0]
        provisioner_overlay = overlay.split("  acceptance-provisioner:\n", 1)[1].split("\n  camera-webrtc-server:\n", 1)[0]
        self.assertNotIn("ODM_AGENT_A_ENV_FILE", browser_overlay)
        self.assertNotIn("ODM_CAMERA_AUTH_TOKEN", browser_overlay)
        self.assertIn("/device-credentials/odm-agent-a.env", provisioner_overlay)
        self.assertIn('CAMERA_CONTROL_TOKEN: ""', browser_overlay)

    def test_browser_api_request_context_includes_the_task_ca(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        browser = compose.split("  acceptance-browser:\n", 1)[1].split("\n  camera-platform:\n", 1)[0]
        self.assertIn("SSL_CERT_FILE: /run/acceptance-ca.pem", browser)
        self.assertIn("NODE_EXTRA_CA_CERTS: /run/acceptance-ca.pem", browser)
        self.assertIn("authentik-ca.pem:/run/acceptance-ca.pem:ro", browser)
        self.assertNotIn("NODE_TLS_REJECT_UNAUTHORIZED", browser)

    def test_odm_compose_layer_is_opt_in_and_agents_are_control_network_only(self):
        overlay = (ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml").read_text()
        self.assertIn("odm-agent-a:", overlay)
        self.assertIn("odm-agent-b:", overlay)
        self.assertEqual(overlay.count("networks: [camera-control]"), 2)
        self.assertNotIn("docker.sock", overlay)
        self.assertIn("cap_drop: [ALL]", overlay)
        self.assertIn("read_only: true", overlay)
        original = runner.ODM_MODE
        try:
            runner.ODM_MODE = True
            with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout="ok", stderr="")) as call:
                runner.compose("/tmp/private.env", "test-project", "config")
            argv = call.call_args.args[0]
            self.assertIn(str(runner.COMPOSE_ODM_ACCEPTANCE), argv)
            runner.ODM_MODE = False
            with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout="ok", stderr="")) as call:
                runner.compose("/tmp/private.env", "test-project", "config")
            self.assertNotIn(str(runner.COMPOSE_ODM_ACCEPTANCE), call.call_args.args[0])
        finally:
            runner.ODM_MODE = original

    def test_odm_mode_adds_only_two_camera_identity_mappings_and_private_agent_env(self):
        original = runner.ODM_MODE
        try:
            with tempfile.TemporaryDirectory() as directory:
                runtime = Path(directory)
                runtime.mkdir(exist_ok=True)
                for name in ("device-tls", "videos"):
                    (runtime / name).mkdir()
                runner.ODM_MODE = False
                normal_path, _ = runner.make_environment(runtime, "normal", "172.30.240.0/24",
                    {"api": 8080, "ui": 443, "auth": 443, "webrtc": 443, "ice": 8189, "mtx": 9997}, "spki")
                normal = runner.read_environment_file(normal_path)
                self.assertEqual(len(json.loads(normal["SUBPILOT_OIDC_MAPPINGS_JSON"])), 4)
                self.assertEqual(len(json.loads(normal["SUBPILOT_MEDIA_SESSION_MAPPINGS_JSON"])), 4)
                self.assertNotIn("VIRTUAL_CAMERA_CATALOG_JSON", normal)
                # The function creates exclusive files; use a fresh runtime for the ODM case.
            with tempfile.TemporaryDirectory() as directory:
                runtime = Path(directory)
                for name in ("device-tls", "videos"):
                    (runtime / name).mkdir()
                runner.ODM_MODE = True
                env_path, _ = runner.make_environment(runtime, "odm", "172.30.240.0/24",
                    {"api": 8080, "ui": 443, "auth": 443, "webrtc": 443, "ice": 8189, "mtx": 9997}, "spki")
                values = runner.read_environment_file(env_path)
                self.assertEqual(len(json.loads(values["SUBPILOT_OIDC_MAPPINGS_JSON"])), 6)
                self.assertEqual(len(json.loads(values["SUBPILOT_MEDIA_SESSION_MAPPINGS_JSON"])), 6)
                catalog = json.loads(values["VIRTUAL_CAMERA_CATALOG_JSON"])
                self.assertEqual({entry["camera_id"] for entry in catalog},
                                 {"TM-CAM-9001", "TM-CAM-9002"})
                self.assertNotIn("path", catalog[0])
                for name in ("ODM_AGENT_A_ENV_FILE", "ODM_AGENT_B_ENV_FILE"):
                    info = Path(values[name]).stat()
                    self.assertEqual(info.st_mode & 0o777, 0o600)
                self.assertEqual(values["ODM_ACCEPTANCE_SPEC_VERSION"], "1.1.0")
                self.assertEqual(values["ODM_HARNESS_SPEC_VERSION"], "1.0.1")
        finally:
            runner.ODM_MODE = original

    def test_suspend_aware_deadline_counts_wall_time_when_monotonic_pauses(self):
        started = (1000.0, 50.0)
        resumed = (2350.0, 50.2)
        self.assertEqual(runner._elapsed_with_suspend(started, resumed), 1350.0)
        self.assertGreater(runner._suspend_gap(started, resumed), 1300.0)

    def test_suspend_aware_deadline_uses_monotonic_time_during_normal_runtime(self):
        started = (1000.0, 50.0)
        current = (1005.0, 55.0)
        self.assertEqual(runner._elapsed_with_suspend(started, current), 5.0)
        self.assertEqual(runner._suspend_gap(started, current), 0.0)

    def test_bounded_process_captures_output(self):
        result = runner._run_bounded_process(
            [os.sys.executable, "-c", "print('bounded')"], timeout=5
        )
        self.assertEqual(result.returncode, 0)
        self.assertEqual(result.stdout.strip(), "bounded")

    def test_authentik_discovery_is_ready_before_camera_platform_start(self):
        source = RUNNER.read_text()
        auth_start = source.index('auth_start = compose(')
        discovery_wait = source.index('"--wait-authentik"', auth_start)
        camera_start = source.index('camera_start = compose(', discovery_wait)
        ownership_check = source.index('ownership = verify_owned_resources(env_path, project)', camera_start)
        self.assertLess(auth_start, discovery_wait)
        self.assertLess(discovery_wait, camera_start)
        self.assertLess(camera_start, ownership_check)

    def test_single_subscriber_mode_selects_only_the_single_subscriber_browser_case(self):
        cases = runner.browser_acceptance_cases(single_subscriber_only=True)
        self.assertEqual([case[0] for case in cases], ["Live lab: single subscriber media lifecycle"])
        self.assertTrue({"Authentik login", "Persistent BFF session after navigation", "Owned camera listing"}.issubset(set(cases[0][1])))

    def test_four_subscriber_mode_selects_only_playback_recovery_and_restart_cases(self):
        cases = runner.browser_acceptance_cases(four_subscriber_only=True)
        self.assertEqual([case[0] for case in cases], [
            "Live lab: four cameras",
            "Live lab: camera failure isolation and recovery",
            "Live lab: persistent BFF session",
        ])
        self.assertIn("Four distinct camera feeds", cases[0][1])
        self.assertIn("Cross-tenant denial", cases[0][1])
        self.assertIn("Protected playback after platform restart", cases[2][1])

    def test_playback_restart_mode_selects_only_focused_single_subscriber_case(self):
        cases = runner.browser_acceptance_cases(playback_restart_only=True)
        self.assertEqual([case[0] for case in cases], ["Live lab: single-subscriber playback restart cycles"])
        self.assertEqual(cases[0][1], ["Single-subscriber playback stop/restart cycles"])

    def test_four_feed_mode_selects_only_concurrent_startup_and_renewal_gate(self):
        cases = runner.browser_acceptance_cases(four_feed_only=True)
        self.assertEqual([case[0] for case in cases], ["Live lab: four-feed startup and renewal"])
        self.assertIn("Four simultaneous advancing feeds", cases[0][1])
        self.assertIn("Two media renewals", cases[0][1])
        self.assertNotIn("Five stop/restart cycles per viewer", cases[0][1])

    def test_four_camera_fixture_generates_distinct_visible_media_markers(self):
        source = RUNNER.read_text()
        self.assertIn('("IMG_1309.MOV", "red")', source)
        self.assertIn('("IMG_1314.MOV", "lime")', source)
        self.assertIn('("IMG_1374.MOV", "blue")', source)
        self.assertIn('("IMG_1304.MOV", "yellow")', source)
        self.assertIn('drawbox=x=0:y=0:w=100:h=60:color={marker_color}:t=fill', source)

    def test_frame_observation_is_not_blocked_by_unresponsive_webrtc_stats(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        snapshot = source.split("def _frame_snapshot", 1)[1].split("def _wait_video", 1)[0]
        wait_video = source.split("def _wait_video", 1)[1].split("def _assert_advances", 1)[0]
        self.assertIn("setTimeout(() => finish(null), 1500)", snapshot)
        self.assertIn("rtcStatsUnavailable", snapshot)
        self.assertIn("last.get(\"rtcStatsUnavailable\")", wait_video)
        self.assertIn("video.getVideoPlaybackQuality", snapshot)

    def test_browser_process_and_page_crashes_are_reported_and_fail_acceptance(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        self.assertIn('browser.on("disconnected"', source)
        self.assertIn('page.on("crash"', source)
        self.assertIn('"page_crash_events": page_crashes', source)
        self.assertIn('"unexpected_process_disconnects": unexpected_disconnects', source)
        self.assertIn("if page_crashes or unexpected_disconnects:", source)

    def test_api_request_diagnostics_capture_pending_route_and_response_time(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        self.assertIn("def _api_request_diagnostics", source)
        self.assertIn('"response_status"] = response.status', source)
        self.assertIn('"elapsed_ms"] = round', source)
        self.assertIn('"api_requests": _api_request_diagnostics(pages[target_index])', source)

    def test_compose_override_minimum_version_is_checked_before_preflight(self):
        self.assertEqual(runner.require_supported_compose_version("2.24.4"), "2.24.4")
        self.assertEqual(runner.require_supported_compose_version("v5.3.1"), "5.3.1")
        with self.assertRaisesRegex(RuntimeError, "2.24.4 or later"):
            runner.require_supported_compose_version("2.24.3")
        with self.assertRaisesRegex(RuntimeError, "could not be parsed"):
            runner.require_supported_compose_version("Docker Compose v2.24")
        with mock.patch.object(runner, "command", return_value=mock.Mock(stdout="2.24.4\n")) as command:
            self.assertEqual(runner.verify_compose_version(), "2.24.4")
        self.assertEqual(command.call_args.args[0], ["docker", "compose", "version", "--short"])

    def test_authentik_readiness_requires_exact_configured_issuer(self):
        source = (ROOT / "simulators/mobile-client/fixtures/acceptance/provision.py").read_text()
        self.assertIn('document.get("issuer") == "https://authentik.test/application/o/subpilot-acceptance/"', source)
        self.assertNotIn(".endswith(\"/application/o/subpilot-acceptance\")", source)

    def test_authentik_timeout_diagnostic_identifies_path_without_query(self):
        with mock.patch.object(provisioner.urllib.request, "urlopen", side_effect=TimeoutError):
            with self.assertRaisesRegex(provisioner.AuthentikTransientError, r"GET /api/v3/core/providers/ service is unavailable \(TimeoutError\)") as raised:
                provisioner.authentik_request(
                    "https://authentik.test/api/v3/core/providers/?token=private-query", "synthetic-token"
                )
        self.assertNotIn("private-query", str(raised.exception))

    def test_authentik_get_error_detail_is_bounded_and_redacts_secrets(self):
        error = provisioner.urllib.error.HTTPError(
            "https://authentik.test/api/v3/propertymappings/provider/scope/", 400, "Bad Request", {},
            io.BytesIO(b'{"detail":"invalid synthetic-secret-value filter"}')
        )
        with mock.patch.dict(os.environ, {"SUBPILOT_OIDC_CLIENT_SECRET": "synthetic-secret-value"}), \
             mock.patch.object(provisioner.urllib.request, "urlopen", side_effect=error):
            with self.assertRaisesRegex(RuntimeError, r"GET /api/v3/propertymappings/provider/scope/ returned HTTP 400") as raised:
                provisioner.authentik_request(
                    "https://authentik.test/api/v3/propertymappings/provider/scope/?managed=synthetic", "synthetic-token"
                )
        self.assertIn("invalid", str(raised.exception))
        self.assertNotIn("synthetic-secret-value", str(raised.exception))
        self.assertNotIn("managed=synthetic", str(raised.exception))

    def test_oidc_challenge_wait_does_not_block_callback_navigation(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        login = source.split("def _sign_in_sim01_oidc", 1)[1].split("def _claim_sim01_camera", 1)[0]
        challenge_loop = login.split("for stage_index in range(4):", 1)[1].split("phase = \"return navigation to subscriber\"", 1)[0]
        self.assertNotIn("wait_for_load_state", challenge_loop)
        self.assertIn("303 not in callback_responses", challenge_loop)
        self.assertIn("303 in callback_responses", challenge_loop)

    def test_oidc_unsupported_challenge_waits_for_pending_callback(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        wait = source.split("def _await_oidc_terminal_transition", 1)[1].split("def _sign_in_sim01_oidc", 1)[0]
        login = source.split("def _sign_in_sim01_oidc", 1)[1].split("def _claim_sim01_camera", 1)[0]
        self.assertIn("303 in callback_responses", wait)
        self.assertIn("page.wait_for_timeout(100)", wait)
        self.assertLess(login.index("_await_oidc_terminal_transition"), login.index('raise AssertionError("Authentik presented an unsupported login challenge")'))

    def test_all_disposable_compose_networks_must_block_egress(self):
        runner.require_egress_restricted_networks({"networks": {"store": {"internal": True}, "default": {"internal": True}}})
        with self.assertRaisesRegex(RuntimeError, "not Docker-internal"):
            runner.require_egress_restricted_networks({"networks": {"default": {"driver_opts": {"com.docker.network.bridge.enable_ip_masquerade": "false"}}}})
        with self.assertRaisesRegex(RuntimeError, "external"):
            runner.require_egress_restricted_networks({"networks": {"external": {"external": True, "internal": True}}})

    def test_gate_a_rejects_foreign_container_attached_to_project_network(self):
        endpoint_id = "f" * 64
        network, foreign = network_endpoint_fixture(endpoint_id, endpoint_id, "1" * 64, "shared-sim01", "shared-service")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([foreign]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_accepts_only_own_containers_attached_to_project_network(self):
        endpoint_id = "a" * 64
        network, owned = network_endpoint_fixture(endpoint_id, endpoint_id, "2" * 64, "subpilot-test", "subpilot-api")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")):
            runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_resolves_display_name_then_verifies_exact_network_attachment(self):
        container_id, endpoint_id = "b" * 64, "3" * 64
        network, owned = network_endpoint_fixture(container_id, container_id, endpoint_id, "subpilot-test", "subpilot-camera-platform-1")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")) as inspect:
            runner.verify_network_endpoint_ownership([network], "subpilot-test")
        self.assertEqual(inspect.call_args.args[0], ["docker", "inspect", "subpilot-camera-platform-1"])

    def test_gate_a_verifies_docker_desktop_ep_key_against_network_endpoint_id(self):
        container_id, endpoint_id = "e" * 64, "4" * 64
        network, owned = network_endpoint_fixture("ep-" + endpoint_id, container_id, endpoint_id, "subpilot-test", "subpilot-api")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")) as inspect:
            runner.verify_network_endpoint_ownership([network], "subpilot-test")
        self.assertEqual(inspect.call_args.args[0], ["docker", "inspect", "subpilot-api"])

    def test_gate_a_rejects_stale_network_endpoint_attachment(self):
        container_id, endpoint_id = "7" * 64, "8" * 64
        network, owned = network_endpoint_fixture(container_id, container_id, endpoint_id, "subpilot-test", "subpilot-api")
        network["Containers"][container_id]["EndpointID"] = "9" * 64
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_rejects_network_id_mismatch(self):
        container_id, endpoint_id = "2" * 64, "3" * 64
        network, owned = network_endpoint_fixture(container_id, container_id, endpoint_id, "subpilot-test", "subpilot-api")
        owned["NetworkSettings"]["Networks"]["subpilot_default"]["NetworkID"] = "4" * 64
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_rejects_ep_key_with_wrong_endpoint_id(self):
        container_id, endpoint_id = "5" * 64, "6" * 64
        network, owned = network_endpoint_fixture("ep-" + "7" * 64, container_id, endpoint_id, "subpilot-test", "subpilot-api")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_rejects_name_reuse_with_a_different_container_id(self):
        endpoint_id = "c" * 64
        network, replacement = network_endpoint_fixture(endpoint_id, "d" * 64, "5" * 64, "subpilot-test", "reused-name")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([replacement]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_gate_a_rejects_abbreviated_endpoint_ids(self):
        network, owned = network_endpoint_fixture("owned-", "6" * 64, "6" * 64, "subpilot-test", "subpilot-api")
        with mock.patch.object(runner, "command", return_value=mock.Mock(returncode=0, stdout=json.dumps([owned]), stderr="")):
            with self.assertRaisesRegex(RuntimeError, "non-project container endpoint"):
                runner.verify_network_endpoint_ownership([network], "subpilot-test")

    def test_authentik_bootstrap_token_is_deleted_and_old_key_rejected(self):
        with mock.patch.object(provisioner, "authentik_request", side_effect=[
            {"identifier": "authentik-bootstrap-token"}, None,
            RuntimeError("isolated Authentik provisioning returned HTTP 403"),
        ]) as request:
            provisioner.revoke_bootstrap_token("https://authentik.test:22003/api/v3", "synthetic-bootstrap-token", ssl.create_default_context())
        self.assertEqual(request.call_args_list[0].args[0], "https://authentik.test:22003/api/v3/core/tokens/authentik-bootstrap-token/")
        self.assertEqual(request.call_args_list[1].args[2], "DELETE")
        self.assertEqual(request.call_args_list[2].args[0], "https://authentik.test:22003/api/v3/core/tokens/authentik-bootstrap-token/")

    def test_authentik_bootstrap_token_revocation_fails_if_old_key_still_works(self):
        with mock.patch.object(provisioner, "authentik_request", side_effect=[{"identifier": "authentik-bootstrap-token"}, None, {"identifier": "authentik-bootstrap-token"}]):
            with self.assertRaisesRegex(RuntimeError, "remained valid"):
                provisioner.revoke_bootstrap_token("https://authentik.test:22003/api/v3", "synthetic-bootstrap-token", ssl.create_default_context())

    def test_authentik_bootstrap_token_revocation_fails_closed_on_unverified_error(self):
        with mock.patch.object(provisioner, "authentik_request", side_effect=[{"identifier": "authentik-bootstrap-token"}, None, RuntimeError("isolated Authentik provisioning returned HTTP 404")]):
            with self.assertRaisesRegex(RuntimeError, "could not be verified") as raised:
                provisioner.revoke_bootstrap_token("https://authentik.test:22003/api/v3", "synthetic-bootstrap-token", ssl.create_default_context())
        self.assertNotIn("synthetic-bootstrap-token", str(raised.exception))

    def test_authentik_bootstrap_token_must_be_confirmed_before_delete(self):
        with mock.patch.object(provisioner, "authentik_request", return_value={"identifier": "unexpected-token"}) as request:
            with self.assertRaisesRegex(RuntimeError, "could not be verified before revocation"):
                provisioner.revoke_bootstrap_token("https://authentik.test:22003/api/v3", "synthetic-bootstrap-token", ssl.create_default_context())
        request.assert_called_once()

    def test_failed_login_marks_only_login_failed_and_later_criteria_blocked(self):
        matrix = {name: "BLOCKED" for name in ("Authentik login", "Owned camera listing", "Protected WebRTC playback")}
        failed = runner.record_browser_case_failure(
            matrix,
            "Live lab: four cameras",
            ["Authentik login", "Owned camera listing", "Protected WebRTC playback"],
            "AssertionError: OIDC staged login failed",
        )
        self.assertEqual(failed, ["Authentik login"])
        self.assertEqual(matrix["Authentik login"], "FAIL")
        self.assertEqual(matrix["Owned camera listing"], "BLOCKED")
        self.assertEqual(matrix["Protected WebRTC playback"], "BLOCKED")

    def test_uninstrumented_case_failure_does_not_fail_unreached_criteria(self):
        criteria = ["Cross-tenant denial", "Protected WebRTC playback", "60-second advancing video"]
        matrix = {criterion: "BLOCKED" for criterion in criteria}
        failed = runner.record_browser_case_failure(matrix, "Live lab: single subscriber media lifecycle", criteria,
                                                    "FAIL: Live lab: single subscriber media lifecycle: AssertionError")
        self.assertEqual(failed, [])
        self.assertEqual(set(matrix.values()), {"BLOCKED"})

    def test_gate_a_positive_isolation_violations_are_failures(self):
        for evidence in ("network has a non-project container endpoint", "project container joined an unowned network", "project container uses an unowned volume", "isolated service uses a published host port"):
            self.assertTrue(runner.isolation_violation_detected(evidence), evidence)
        self.assertFalse(runner.isolation_violation_detected("network endpoint identity could not be inspected"))

    def test_blocked_case_preserves_proven_pass_and_fail_criteria(self):
        matrix = {"Authentik login": "PASS", "Owned camera listing": "FAIL", "Protected WebRTC playback": "BLOCKED"}
        runner.block_unreached_criteria(matrix, matrix.keys())
        self.assertEqual(matrix, {"Authentik login": "PASS", "Owned camera listing": "FAIL", "Protected WebRTC playback": "BLOCKED"})

    def test_explicit_criterion_failure_preserves_prior_pass_and_blocks_downstream(self):
        criteria = ["Cross-tenant denial", "Protected WebRTC playback", "60-second advancing video"]
        matrix = {criterion: "BLOCKED" for criterion in criteria}
        output = "ACCEPTANCE_CRITERION Cross-tenant denial PASS\nACCEPTANCE_CRITERION Protected WebRTC playback FAIL"
        failed = runner.record_browser_case_failure(matrix, "Live lab: single subscriber media lifecycle", criteria, output)
        self.assertEqual(failed, ["Protected WebRTC playback"])
        self.assertEqual(matrix, {"Cross-tenant denial": "PASS", "Protected WebRTC playback": "FAIL", "60-second advancing video": "BLOCKED"})

    def test_callback_303_waits_for_registered_bff_origin(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        login = source.split("def _sign_in_sim01_oidc", 1)[1].split("def _claim_sim01_camera", 1)[0]
        callback_check = login.index("if 303 not in callback_responses and urlsplit(page.url).hostname")
        origin_wait = login.index('page.wait_for_function("expected => window.location.origin === expected"')
        session_check = login.index("/api/v1/auth/session", origin_wait)
        self.assertLess(callback_check, origin_wait)
        self.assertLess(origin_wait, session_check)
        self.assertIn("303 not in callback_responses", login)

    def test_subscriber_camera_list_checks_canonical_camera_id_field(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        self.assertIn("item.camera?.camera_id === camera", source)
        self.assertIn("map(item => item.camera?.camera_id)", source)
        self.assertNotIn("item.camera?.id", source)

    def test_live_acceptance_emits_criterion_level_evidence(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        for criterion in (
            "Authentik login", "Persistent BFF session after navigation", "Owned camera listing",
            "Cross-tenant denial", "Protected WebRTC playback", "60-second advancing video",
            "Two media renewals", "Logout revocation", "No leaked MediaMTX readers",
            "Four independent browser contexts", "Four simultaneous advancing feeds",
            "Five stop/restart cycles per viewer", "Unaffected viewers continue",
            "Camera interruption and recovery", "Persistent BFF session after restart",
            "Four distinct camera feeds", "Protected playback after platform restart",
        ):
            self.assertTrue(any(f'_criterion_{method}("{criterion}"' in source for method in ("status", "check", "run", "attempt", "group")), criterion)

    def test_unaffected_viewer_pass_is_emitted_only_after_all_recovery_peers(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        recovery = source.split("def test_live_failure_isolation_and_recovery", 1)[1].split("def test_live_persistent_bff_session_after_platform_restart", 1)[0]
        four_camera = source.split("def test_live_four_camera_playback_independent_stop_restart_cycles_and_audio", 1)[1].split("def test_live_shared_camera_viewers_are_independent", 1)[0]
        self.assertEqual(recovery.count('_criterion_group("Unaffected viewers continue"'), 1)
        self.assertNotIn('_criterion_status("Unaffected viewers continue", "PASS")', recovery)
        self.assertNotIn('_criterion_run("Unaffected viewers continue"', four_camera)

    def test_playwright_locators_are_not_compared_by_python_object_identity(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        self.assertNotIn("frame_panel == panel", source)
        self.assertNotIn("frame_panel != panel", source)

    def test_platform_restart_readiness_failure_is_explicit(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        restart = source.split("def test_live_persistent_bff_session_after_platform_restart", 1)[1].split("CAMEMU_CAMERA_FIXTURES", 1)[0]
        self.assertIn('_criterion_status("Persistent BFF session after restart", "FAIL")', restart)
        self.assertIn('_criterion_check("Persistent BFF session after restart"', restart)

    def test_browser_case_failure_uses_acceptance_criterion_key(self):
        matrix = {"Observer authorization failures": "BLOCKED"}
        criteria = ["Observer authorization failures"]
        failed = runner.record_browser_case_failure(matrix, "observer authorization", criteria,
                                                    "ACCEPTANCE_CRITERION Observer authorization failures FAIL")
        self.assertEqual(failed, criteria)
        for criterion in failed:
            matrix[criterion] = "FAIL"
        self.assertEqual(matrix["Observer authorization failures"], "FAIL")

    def test_private_runtime_is_removed_after_failure_when_teardown_succeeds(self):
        self.assertFalse(runner.should_preserve_private_runtime(keep_requested=False, cleanup_blocked=False))
        self.assertTrue(runner.should_preserve_private_runtime(keep_requested=False, cleanup_blocked=True))
        self.assertTrue(runner.should_preserve_private_runtime(keep_requested=True, cleanup_blocked=False))

    def test_private_runtime_removal_failure_is_reportable(self):
        with mock.patch.object(runner.shutil, "rmtree", side_effect=PermissionError):
            removed, error = runner.remove_private_runtime("/private/test-runtime")
        self.assertFalse(removed)
        self.assertEqual(error, "PermissionError")

    def test_media_failure_diagnostics_are_bounded_and_redacted(self):
        output = mock.Mock(returncode=0, stdout='ERR: WHEP "Authorization": "Basic dXNlcjpwYXNz" "Cookie": "opaque-cookie-value"\nINFO: regular startup\n', stderr="")
        with mock.patch.object(runner, "verify_media_logs_do_not_contain_credentials"), \
             mock.patch.object(runner, "compose", return_value=output), \
             mock.patch.object(runner, "generated_runtime_secrets", return_value=[]):
            lines = runner.sanitized_media_failure_logs("private.env", "subpilot-test")
        self.assertEqual(len(lines), 1)
        self.assertIn("WHEP", lines[0])
        self.assertNotIn("dXNlcjpwYXNz", lines[0])
        self.assertNotIn("opaque-cookie-value", lines[0])

    def test_media_diagnostics_redact_ice_and_show_edge_upstream_status(self):
        raw = "\n".join((
            "mediamtx-1 | a=ice-ufrag:short-secret a=ice-pwd:long-secret",
            'mediamtx-edge-1 | 10.0.0.2 [24/Oct/2026] "POST /vlab-cam-001/whep HTTP/1.1" 400 upstream=400 24',
            "virtual-camera-lab-1 | publisher ready path=vlab-cam-001 codec=VP8",
        ))
        with mock.patch.object(runner, "verify_media_logs_do_not_contain_credentials"), \
             mock.patch.object(runner, "compose", return_value=mock.Mock(returncode=0, stdout=raw, stderr="")), \
             mock.patch.object(runner, "generated_runtime_secrets", return_value=[]):
            lines = runner.sanitized_media_failure_logs("private.env", "subpilot-test")
        combined = "\n".join(lines)
        self.assertIn("a=ice-ufrag:[redacted]", combined)
        self.assertIn("a=ice-pwd:[redacted]", combined)
        self.assertIn("upstream=400", combined)
        self.assertIn("publisher ready path=vlab-cam-001", combined)
        self.assertNotIn("short-secret", combined)
        self.assertNotIn("long-secret", combined)

    def test_media_log_credential_scan_includes_every_diagnostic_service(self):
        with mock.patch.object(runner, "compose", return_value=mock.Mock(returncode=0, stdout="", stderr="")) as compose, \
             mock.patch.object(runner, "generated_runtime_secrets", return_value=[]):
            runner.verify_media_logs_do_not_contain_credentials("private.env", "subpilot-test")
        self.assertEqual(compose.call_args.args[3:], ("--no-color", "camera-platform", "camera-webrtc-server", "mediamtx", "mediamtx-edge", "virtual-camera-lab"))

    def test_odm_media_log_scan_includes_agent_credentials_and_agent_services(self):
        original = runner.ODM_MODE
        try:
            with tempfile.TemporaryDirectory(prefix="subpilot-odm-logscan-") as tmp:
                runtime = Path(tmp)
                for name in ("device-tls", "videos"):
                    (runtime / name).mkdir()
                runner.ODM_MODE = True
                env_path, _ = runner.make_environment(runtime, "subpilot-odm-logscan", "172.30.240.0/24",
                    {"api": 24001, "ui": 24002, "auth": 24003, "webrtc": 24004, "ice": 24005, "mtx": 24006}, "spki")
                values = runner.read_environment_file(env_path)
                token = values["ODM_CAMERA_AUTH_TOKEN_A"]
                output = mock.Mock(returncode=0, stdout="odm-agent-a leaked " + token, stderr="")
                with mock.patch.object(runner, "compose", return_value=output) as compose:
                    with self.assertRaisesRegex(RuntimeError, "generated credential values") as raised:
                        runner.verify_media_logs_do_not_contain_credentials(env_path, "subpilot-odm-logscan")
                self.assertNotIn(token, str(raised.exception))
                self.assertIn("odm-agent-a", compose.call_args.args)
                self.assertIn("odm-agent-b", compose.call_args.args)
        finally:
            runner.ODM_MODE = original

    def test_whep_error_body_omits_details_when_secret_registry_is_unavailable(self):
        source = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        helper = source.split("def _safe_whep_error_text", 1)[1].split("def _safe_whep_error_body", 1)[0]
        self.assertIn('if not registry:\n        return "unavailable:redaction-registry"', helper)
        self.assertIn('except (OSError, json.JSONDecodeError):\n        return "unavailable:redaction-registry"', helper)
        self.assertIn('if not isinstance(private_values, list)', helper)
        self.assertNotIn('private_values = []', helper)

    def test_media_failure_diagnostics_are_capped(self):
        raw = "\n".join(f"mediamtx-1 | {index} " + ("x" * 600) for index in range(60))
        with mock.patch.object(runner, "verify_media_logs_do_not_contain_credentials"), \
             mock.patch.object(runner, "compose", return_value=mock.Mock(returncode=0, stdout=raw, stderr="")), \
             mock.patch.object(runner, "generated_runtime_secrets", return_value=[]):
            lines = runner.sanitized_media_failure_logs("private.env", "subpilot-test")
        self.assertEqual(len(lines), 40)
        self.assertLessEqual(max(map(len, lines)), 500)

    def test_authentik_failure_diagnostics_are_timestamped_bounded_and_redacted(self):
        raw = "2026-10-24T14:50:00Z authentik-server | ERROR blueprint import delayed Authorization: Bearer generated-token\n"
        output = mock.Mock(returncode=0, stdout=raw, stderr="")
        with mock.patch.object(runner, "verify_authentik_logs_do_not_contain_credentials"), \
             mock.patch.object(runner, "compose", return_value=output) as compose, \
             mock.patch.object(runner, "generated_runtime_secrets", return_value=[]):
            lines = runner.sanitized_authentik_failure_logs("private.env", "subpilot-test")
        self.assertIn("--timestamps", compose.call_args.args)
        self.assertIn("2026-10-24T14:50:00Z", lines[0])
        self.assertIn("blueprint import delayed", lines[0])
        self.assertNotIn("generated-token", lines[0])
        self.assertLessEqual(len(lines), 30)

    def test_provisioner_writes_secret_evidence_as_private_atomic_json(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-private-json-") as tmp:
            target = Path(tmp) / "device-credentials.json"
            provisioner.write_private_json(str(target), {"TM-CAM-0005": "synthetic-device-credential"})
            self.assertEqual(json.loads(target.read_text())["TM-CAM-0005"], "synthetic-device-credential")
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            self.assertFalse(target.with_suffix(".json.tmp").exists())

    def test_authentik_credentials_are_set_only_after_tls_verified_references(self):
        responses = {
            "/flows/instances/default-provider-authorization-implicit-consent/": {"pk": "auth-flow"},
            "/flows/instances/default-authentication-flow/": {"pk": "login-flow"},
            "/flows/instances/default-provider-invalidation-flow/": {"pk": "logout-flow"},
            "/propertymappings/provider/scope/": {"results": [{"pk": "openid-map"}]},
            "/providers/oauth2/": {"results": [{"pk": 7, "authorization_flow": "auth-flow", "invalidation_flow": "logout-flow", "property_mappings": ["openid-map"]}]},
            "/core/applications/": {"results": [{"pk": "app-uuid", "provider": 7}]},
        }
        for index in range(1, 5):
            responses[f"/core/users/?username=subpilot-0{index}"] = {"results": [{"pk": index}]}

        transient = {"count": 0}
        writes = {"patch": 0, "password": 0}

        def request(url, token, method="GET", payload=None, context=None):
            self.assertTrue(context.check_hostname)
            self.assertEqual(context.verify_mode, ssl.CERT_REQUIRED)
            if method == "GET" and transient["count"] == 0:
                transient["count"] += 1
                raise provisioner.AuthentikTransientError("isolated Authentik provisioning service is unavailable (TimeoutError)")
            if method == "PATCH":
                writes["patch"] += 1
                self.assertTrue(all(key in responses for key in responses if key.startswith("/flows/instances/")))
                self.assertEqual(payload, {"client_secret": "generated-oidc-secret", "authentication_flow": "login-flow"})
                responses["/providers/oauth2/"]["results"][0]["authentication_flow"] = "login-flow"
                return {}
            if method == "POST":
                writes["password"] += 1
                self.assertIn("/set_password/", url)
                self.assertIn(payload["password"], ["generated-subscriber-password"] * 4)
                return None
            return next(value for path, value in responses.items() if path in url)

        with mock.patch.dict(os.environ, {
            "AUTHENTIK_BOOTSTRAP_TOKEN": "generated-bootstrap-token",
            "SUBPILOT_OIDC_CLIENT_ID": "subpilot-acceptance-client-id",
            "SUBPILOT_OIDC_CLIENT_SECRET": "generated-oidc-secret",
            "SUBPILOT_OIDC_REDIRECT_URI": "http://localhost:22001/auth/callback",
            "SIM01_ACCEPTANCE_AUTH_PORT": "22003",
            **{f"SUBPILOT_USER_{index}_PASSWORD": "generated-subscriber-password" for index in range(1, 5)},
        }), mock.patch.object(provisioner, "authentik_request", side_effect=request), mock.patch.object(provisioner.ssl, "create_default_context", return_value=ssl.create_default_context()), mock.patch.object(provisioner.time, "sleep"):
            provisioner.provision_oidc()
        self.assertEqual(transient["count"], 1)
        self.assertEqual(writes, {"patch": 1, "password": 4})

    def test_authentik_readiness_timeout_fails_without_retrying_writes(self):
        calls = []

        def unavailable(url, token, method="GET", payload=None, context=None):
            calls.append(method)
            raise provisioner.AuthentikTransientError("isolated Authentik provisioning service is unavailable (TimeoutError)")

        with mock.patch.dict(os.environ, {
            "AUTHENTIK_BOOTSTRAP_TOKEN": "generated-bootstrap-token",
            "SUBPILOT_OIDC_CLIENT_ID": "subpilot-acceptance-client-id",
            "SUBPILOT_OIDC_CLIENT_SECRET": "generated-oidc-secret",
            "SUBPILOT_OIDC_REDIRECT_URI": "http://localhost:22001/auth/callback",
        }), mock.patch.object(provisioner, "authentik_request", side_effect=unavailable), \
             mock.patch.object(provisioner.ssl, "create_default_context", return_value=ssl.create_default_context()), \
             mock.patch.object(provisioner, "AUTHENTIK_BLUEPRINT_READINESS_TIMEOUT_SECONDS", 1), \
             mock.patch.object(provisioner.time, "monotonic", side_effect=(0, 2, 2)), \
             mock.patch.object(provisioner.time, "sleep"):
            with self.assertRaisesRegex(RuntimeError, "did not become ready within 1 seconds.*TimeoutError"):
                provisioner.provision_oidc()
        self.assertEqual(calls, ["GET"])

    def test_media_configuration_keeps_http_authorization_and_scopes_origins(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-mtx-test-") as tmp:
            path = runner.render_mtx(Path(tmp), 23451, 23452, "callback-test")
            config = json.loads(path.read_text())
        self.assertEqual(config["authMethod"], "http")
        self.assertIn("/internal/media/authorize?secret=callback-test", config["authHTTPAddress"])
        self.assertEqual(config["authHTTPExclude"], [])
        self.assertEqual(config["authInternalUsers"], [])
        self.assertEqual(config["webrtcAllowOrigins"], ["https://subscriber.test"])
        self.assertEqual(config["webrtcLocalUDPAddress"], ":8189")
        self.assertEqual(config["webrtcAdditionalHosts"], [])
        self.assertEqual(len(config["paths"]), 4)

    def test_fixture_environment_and_claim_output_are_private_and_separate(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-env-test-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                    {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                    "dGVzdC1zcGtp")
            env_file = runtime / "compose.env"
            evidence = runtime / "evidence"
            self.assertEqual(env_file.stat().st_mode & 0o777, 0o600)
            self.assertEqual(evidence.stat().st_mode & 0o777, 0o700)
            self.assertNotEqual(env_file.parent, evidence)
            values = dict(line.split("=", 1) for line in env_file.read_text().splitlines())
            self.assertIn(str(evidence), values["SIM01_ACCEPTANCE_EVIDENCE_DIR"])
            self.assertIn("subpilot-01", values["SUBPILOT_OIDC_MAPPINGS_JSON"])
            self.assertIn("tenant-subpilot-04", values["SUBPILOT_OIDC_MAPPINGS_JSON"])
            self.assertIn("CAMERA_AUTH_PROFILE", values)
            self.assertEqual(values["VIRTUAL_CAMERA_ID"], "'TM-CAM-9999'")
            self.assertNotEqual(values["VIRTUAL_CAMERA_ID"], f"'{runner.CAMERAS[0][0]}'")
            self.assertEqual(values["APP_ENV"], "'development'")
            self.assertEqual(values["CAMERA_AUTH_PROFILE"], "'secure'")

    def test_compose_environment_drops_ambient_fixture_overrides(self):
        safe = runner.compose_process_environment({
            "PATH": "/usr/bin", "HOME": "/tmp/home", "DOCKER_CONTEXT": "desktop-linux",
            "SIM01_ACCEPTANCE_RUNTIME_DIR": "/shared/runtime", "SIM_VIDEOS_HOST_DIR": "/shared/videos",
            "COMPOSE_PROJECT_NAME": "sim01", "CAMERA_AUTH_PROFILE": "development",
        })
        self.assertEqual(safe["PATH"], "/usr/bin")
        self.assertEqual(safe["DOCKER_CONTEXT"], "desktop-linux")
        self.assertEqual(safe["COMPOSE_DISABLE_ENV_FILE"], "1")
        self.assertNotIn("SIM01_ACCEPTANCE_RUNTIME_DIR", safe)
        self.assertNotIn("SIM_VIDEOS_HOST_DIR", safe)
        self.assertNotIn("COMPOSE_PROJECT_NAME", safe)
        self.assertNotIn("CAMERA_AUTH_PROFILE", safe)

    def test_resolved_bind_mounts_must_stay_in_worktree_or_private_runtime(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-mount-test-") as tmp:
            runtime = Path(tmp) / "runtime"
            runtime.mkdir()
            private_source = runtime / "private.env"
            private_source.write_text("test only")
            runner.validate_bind_mount_sources({"services": {"fixture": {"volumes": [
                {"type": "bind", "source": str(ROOT / "simulators/mobile-client/app.js")},
                {"type": "bind", "source": str(private_source)},
            ]}}}, runtime)
            with self.assertRaisesRegex(RuntimeError, "bind mount outside"):
                runner.validate_bind_mount_sources({"services": {"fixture": {"volumes": [
                    {"type": "bind", "source": "/shared/runtime/credentials"},
                ]}}}, runtime)

    def test_missing_bind_mount_source_fails_preflight(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-missing-mount-") as tmp:
            runtime = Path(tmp)
            missing = runtime / "acceptance-ca.pem"
            with self.assertRaisesRegex(RuntimeError, "bind mount source is missing"):
                runner.validate_bind_mount_sources({"services": {"acceptance-browser": {"volumes": [
                    {"type": "bind", "source": str(missing)},
                ]}}}, runtime)

    def test_remote_docker_endpoints_are_rejected(self):
        runner.validate_local_docker_endpoint("unix:///var/run/docker.sock")
        for endpoint in ("ssh://docker.example.invalid", "tcp://docker.example.invalid:2376", "npipe:////./pipe/docker_engine"):
            with self.subTest(endpoint=endpoint):
                with self.assertRaisesRegex(RuntimeError, "local Unix-socket"):
                    runner.validate_local_docker_endpoint(endpoint)

    def test_provisioner_mount_is_limited_to_claim_output_and_public_ca(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        section = compose.split("  acceptance-provisioner:\n", 1)[1].split("\nnetworks:\n", 1)[0]
        mounts = section.split("    volumes:\n", 1)[1]
        self.assertIn("${SIM01_ACCEPTANCE_EVIDENCE_DIR}:/runtime", mounts)
        self.assertIn("authentik-ca.pem:/run/acceptance-ca.pem:ro", mounts)
        self.assertNotIn("${SIM01_ACCEPTANCE_RUNTIME_DIR}:/runtime", mounts)
        self.assertNotIn("device-tls", mounts)
        self.assertNotIn("compose.env", mounts)

    def test_authentik_blueprint_and_worker_never_receive_test_passwords_or_client_secret(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        blueprint = (ROOT / "simulators/mobile-client/fixtures/acceptance/authentik/subpilot-oidc.yaml").read_text()
        authentik_server = compose.split("  authentik-server:\n", 1)[1].split("  authentik-worker:\n", 1)[0]
        authentik_worker = compose.split("  authentik-worker:\n", 1)[1].split("  authentik-gateway:\n", 1)[0]
        provisioner = compose.split("  acceptance-provisioner:\n", 1)[1].split("\nnetworks:\n", 1)[0]
        for value in ("SUBPILOT_USER_1_PASSWORD", "SUBPILOT_USER_2_PASSWORD", "SUBPILOT_USER_3_PASSWORD", "SUBPILOT_USER_4_PASSWORD", "SUBPILOT_OIDC_CLIENT_SECRET"):
            self.assertNotIn(value, blueprint)
            self.assertNotIn(value, authentik_server)
            self.assertIn(value, provisioner)
        self.assertIn("AUTHENTIK_WEB__BASE_URL: https://authentik.test", authentik_server)
        self.assertIn("AUTHENTIK_BOOTSTRAP_TOKEN: ${SUBPILOT_AUTHENTIK_BOOTSTRAP_TOKEN}", authentik_worker)
        self.assertNotIn("AUTHENTIK_BOOTSTRAP_TOKEN", authentik_server)
        self.assertIn("SUBPILOT_OIDC_REDIRECT_URI: https://subscriber.test/auth/callback", provisioner)

    def test_claim_provisioner_targets_camera_control_alias_for_ip_allowlist(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        provisioner = (ROOT / "simulators/mobile-client/fixtures/acceptance/provision.py").read_text()
        self.assertIn("camera-platform-control", compose)
        self.assertIn('route.connect(("camera-platform-control", 8097))', provisioner)
        self.assertIn('base = "https://camera-platform-control:8097/device/admin/v1/devices"', provisioner)
        runner_source = RUNNER.read_text()
        self.assertIn("DNS:camera-platform,DNS:camera-platform-control", runner_source)

    def test_provisioner_waits_on_read_only_tls_control_route(self):
        self.assertIn("https://camera-platform-control:8097/device/admin/v1/devices/subpilot-readiness/credentials", PROVISIONER.read_text())
        self.assertIn("if exc.code == 405", PROVISIONER.read_text())

    def test_subscriber_https_edge_exposes_test_health_routes_to_camera_platform(self):
        edge = (ROOT / "simulators/mobile-client/fixtures/acceptance/subscriber-edge.conf").read_text()
        self.assertIn("location = /healthz", edge)
        self.assertIn("resolver 127.0.0.11 valid=2s ipv6=off", edge)
        self.assertIn("set $camera_platform camera-platform:8080", edge)
        self.assertIn("proxy_pass http://$camera_platform/healthz", edge)
        self.assertIn("location = /readyz", edge)
        self.assertIn("proxy_pass http://$camera_platform/readyz", edge)
        self.assertIn("proxy_pass http://$camera_platform$request_uri", edge)
        self.assertGreaterEqual(edge.count("proxy_pass http://$camera_platform$request_uri"), 3)
        callback = edge.split("location = /auth/callback {", 1)[1].split("\n    }", 1)[0]
        self.assertIn("error_log /dev/null emerg", callback)

    def test_oidc_login_waits_for_origin_without_waiting_for_full_load_event(self):
        browser = (ROOT / "simulators/mobile-client/test_simulator.py").read_text()
        self.assertIn('page.wait_for_function("expected => window.location.origin === expected", arg=origin, timeout=30000)', browser)
        self.assertNotIn('page.wait_for_url(f"{origin}/**", timeout=30000)', browser)
        self.assertIn("if 303 in callback_responses or urlsplit(page.url).hostname != \"authentik.test\":", browser)

    def test_result_source_provenance_records_dirty_inputs_and_hash(self):
        source = RUNNER.read_text()
        self.assertIn("source_fingerprint_sha256", source)
        self.assertIn("source_changed_files", source)
        self.assertIn("source_dirty", source)
        self.assertIn("latest-result.json", source)

    def test_runtime_shared_resource_pass_is_after_egress_probe(self):
        source = RUNNER.read_text()
        block = source.split('stage = "isolated runtime ownership and network verification"', 1)[1].split('stage = "synthetic credential and ownership provisioning"', 1)[0]
        self.assertLess(block.index("verify_project_egress_blocked"), block.index('matrix["No shared runtime resources"] = "PASS"'))

    def test_oidc_fixture_provisioning_precedes_bff_discovery_readiness(self):
        source = RUNNER.read_text()
        block = source.split('stage = "synthetic credential and ownership provisioning"', 1)[1].split("ownership = verify_owned_resources(env_path, project)\n        process_env", 1)[0]
        self.assertIn('"acceptance-provisioner", check=False', block)
        self.assertNotIn("--wait-authentik", block)

    def test_redis_runtime_volume_is_project_named(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        section = compose.split("  authentik-redis:\n", 1)[1].split("\n  authentik-server:\n", 1)[0]
        self.assertIn("authentik-redis-data:/data", section)
        self.assertIn("  authentik-redis-data:\n", compose)

    def test_mediamtx_health_probe_does_not_require_anonymous_access(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        section = compose.split("  mediamtx:\n", 1)[1].split("\n  virtual-camera-lab:\n", 1)[0]
        self.assertIn("HTTP/1\\\\.[01] (401|403)", section)
        self.assertNotIn("authInternalUsers:", (ROOT / "isp_management_abstraction/scripts/run-subscriber-acceptance.py").read_text())

    def test_teardown_verification_rejects_leftover_project_resources(self):
        with mock.patch.object(runner, "verify_owned_resources", return_value={"containers": 0, "networks": 0, "volumes": 1}):
            with self.assertRaisesRegex(RuntimeError, "teardown left project-owned resources"):
                runner.verify_project_removed({}, "subpilot-disposable")

    def test_egress_verification_probes_every_internal_project_network(self):
        networks = [
            {"Name": "subpilot_default", "Internal": True,
             "Labels": {"com.docker.compose.project": "subpilot-disposable"}},
            {"Name": "subpilot_db", "Internal": True, "Labels": {"com.docker.compose.project": "subpilot-disposable"}},
            {"Name": "shared_default", "Internal": False, "Options": {}, "Labels": {"com.docker.compose.project": "shared"}},
        ]
        result = mock.Mock(returncode=0, stdout="EGRESS_BLOCKED\n")
        with mock.patch.object(runner, "docker_networks", return_value=networks), mock.patch.object(runner, "command", side_effect=[mock.Mock(stdout=""), mock.Mock(stdout=""), result, result]) as command:
            runner.verify_project_egress_blocked("subpilot-disposable")
        self.assertEqual(command.call_count, 4)
        probe_commands = [call.args[0] for call in command.call_args_list[2:]]
        self.assertIn("subpilot_default", probe_commands[0])
        self.assertIn("subpilot_db", probe_commands[1])

    def test_egress_verification_probes_all_shared_service_addresses_and_ports(self):
        networks = [{"Name": "subpilot_default", "Internal": True,
                     "Labels": {"com.docker.compose.project": "subpilot-disposable"}}]
        containers = [
            {"Config": {"Labels": {"com.docker.compose.service": "camera-platform"}},
             "NetworkSettings": {"Networks": {
                 "sim01_default": {"IPAddress": "172.20.0.10", "GlobalIPv6Address": ""},
                 "sim01_control": {"IPAddress": "172.21.0.10", "GlobalIPv6Address": ""},
             }}},
            {"Config": {"Labels": {"com.docker.compose.service": "mediamtx"}},
             "NetworkSettings": {"Networks": {
                 "sim01_media": {"IPAddress": "172.22.0.10", "GlobalIPv6Address": ""},
             }}},
        ]
        blocked = mock.Mock(returncode=0, stdout="EGRESS_BLOCKED\n")
        with mock.patch.object(runner, "docker_networks", return_value=networks), mock.patch.object(
            runner, "command", side_effect=[mock.Mock(stdout="shared-camera"), mock.Mock(stdout="shared-mtx"),
                                             mock.Mock(stdout=json.dumps(containers)), blocked]
        ) as command:
            runner.verify_project_egress_blocked("subpilot-disposable")
        payload = json.loads(command.call_args.args[0][-1])
        endpoints = {tuple(item) for item in payload["endpoints"]}
        self.assertEqual(endpoints, {
            ("172.20.0.10", 8080), ("172.20.0.10", 8097),
            ("172.21.0.10", 8080), ("172.21.0.10", 8097),
            ("172.22.0.10", 8889), ("172.22.0.10", 9997),
        })

    def test_egress_verification_fails_closed_when_probe_can_connect(self):
        networks = [{"Name": "subpilot_default", "Internal": True,
                     "Labels": {"com.docker.compose.project": "subpilot-disposable"}}]
        result = mock.Mock(returncode=2, stdout="EGRESS_ALLOWED 1.1.1.1 443\n")
        with mock.patch.object(runner, "docker_networks", return_value=networks), mock.patch.object(runner, "command", side_effect=[mock.Mock(stdout=""), mock.Mock(stdout=""), result]):
            with self.assertRaisesRegex(RuntimeError, "permits outbound connectivity"):
                runner.verify_project_egress_blocked("subpilot-disposable")

    def test_egress_verification_distinguishes_probe_failure_from_allowed_egress(self):
        networks = [{"Name": "subpilot_default", "Internal": True,
                     "Labels": {"com.docker.compose.project": "subpilot-disposable"}}]
        result = mock.Mock(returncode=125, stdout="", stderr="")
        with mock.patch.object(runner, "docker_networks", return_value=networks), mock.patch.object(runner, "command", side_effect=[mock.Mock(stdout=""), mock.Mock(stdout=""), result]):
            with self.assertRaisesRegex(RuntimeError, "probe container could not run"):
                runner.verify_project_egress_blocked("subpilot-disposable")

    def test_go_failure_diagnostics_redact_generated_passwords(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-redaction-test-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            password_line = next(line for line in env_path.read_text().splitlines() if line.startswith("SUBPILOT_CAMERA_DATABASE_PASSWORD="))
            password = password_line.partition("=")[2].strip("'")
            user = json.loads(runner.read_environment_file(env_path)["SIM01_OIDC_USERS_JSON"])["subpilot-01"]["password"]
            diagnostic = runner.sanitized_test_diagnostics(f"--- FAIL: TestSynthetic (0.1s)\nFAIL: password={password}\nFAIL: user_password={user}", env_path)
        self.assertIn("FAIL: TestSynthetic", diagnostic)
        self.assertNotIn(password, diagnostic)
        self.assertNotIn(user, diagnostic)
        self.assertIn("[redacted]", diagnostic)

    def test_failure_diagnostics_redact_bff_key_claim_secret_cookie_and_media_grant(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-redaction-extended-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            values = runner.read_environment_file(env_path)
            claim_secret = "synthetic-claim-secret-value"
            device_credential = "synthetic-device-credential-value"
            cookie = "synthetic-session-cookie-value"
            media_grant = "synthetic-media-grant-value"
            Path(values["SIM01_CLAIM_SECRETS_FILE"]).write_text(json.dumps({"TM-CAM-0005": claim_secret}))
            Path(values["SIM01_DEVICE_CREDENTIALS_FILE"]).write_text(json.dumps({"TM-CAM-0005": device_credential}))
            Path(values["SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"]).write_text(json.dumps([cookie, media_grant]))
            raw = (f"FAIL: key={values['SUBPILOT_BFF_SESSION_KEY']} claim={claim_secret} "
                   f"device={device_credential} Cookie: {cookie} media_grant={media_grant} https://example.invalid/?token={media_grant}")
            diagnostic = runner.sanitized_test_diagnostics(raw, env_path)
        for value in (values["SUBPILOT_BFF_SESSION_KEY"], claim_secret, device_credential, cookie, media_grant):
            self.assertNotIn(value, diagnostic)
        self.assertIn("FAIL:", diagnostic)

    def test_playback_restart_diagnostics_are_retained_and_redacted(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-restart-diagnostics-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            grant = "synthetic-media-grant-value"
            values = runner.read_environment_file(env_path)
            Path(values["SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"]).write_text(json.dumps([grant]))
            diagnostic = runner.sanitized_test_diagnostics(
                f'PLAYBACK_RESTART_CYCLE {{"whep_status":201,"reader_id":"safe-reader-id","media_grant":"{grant}"}}\n'
                'FOUR_VIEWER_INITIAL_FAILURE {"phase":"initial-decode","subscriber_id":"subpilot-01"}', env_path)
        self.assertIn("PLAYBACK_RESTART_CYCLE", diagnostic)
        self.assertIn("FOUR_VIEWER_INITIAL_FAILURE", diagnostic)
        self.assertIn("safe-reader-id", diagnostic)
        self.assertNotIn(grant, diagnostic)

    def test_browser_runtime_crash_diagnostics_are_retained(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-browser-events-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            diagnostic = runner.sanitized_test_diagnostics(
                'BROWSER_RUNTIME_EVENTS {"case":"Live lab","page_crash_events":0,"unexpected_process_disconnects":0,"intentional_process_disconnects":4}',
                env_path)
        self.assertIn("BROWSER_RUNTIME_EVENTS", diagnostic)
        self.assertIn('"page_crash_events":0', diagnostic)

    def test_malformed_private_secret_evidence_fails_closed(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-malformed-secret-evidence-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            values = runner.read_environment_file(env_path)
            Path(values["SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"]).write_text("not-json")
            with self.assertRaisesRegex(RuntimeError, "private credential evidence is unreadable or invalid"):
                runner.generated_runtime_secrets(env_path)

    def test_provisioner_failure_diagnostics_keep_safe_reason_and_redact_user_password(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-provisioner-redaction-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            password = json.loads(runner.read_environment_file(env_path)["SIM01_OIDC_USERS_JSON"])["subpilot-01"]["password"]
            diagnostic = runner.sanitized_test_diagnostics(f"Provisioning failed: isolated Authentik provisioning returned HTTP 403 {password}", env_path)
        self.assertIn("returned HTTP 403", diagnostic)
        self.assertNotIn(password, diagnostic)

    def test_authentik_log_scan_reports_credential_names_without_values(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-logscan-test-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            values = runner.read_environment_file(env_path)
            leaked_value = values["SUBPILOT_AUTHENTIK_SECRET_KEY"]
            with mock.patch.object(runner, "compose", return_value=mock.Mock(returncode=0, stdout=f"worker log contains {leaked_value}", stderr="")):
                with self.assertRaisesRegex(RuntimeError, "SUBPILOT_AUTHENTIK_SECRET_KEY") as raised:
                    runner.verify_authentik_logs_do_not_contain_credentials(env_path, "subpilot-20261023-a1b2c3d4")
            self.assertNotIn(leaked_value, str(raised.exception))

    def test_https_edge_log_check_rejects_oidc_query_strings(self):
        unsafe = mock.Mock(returncode=0, stdout='client [time] "GET /auth/callback?code=synthetic&state=synthetic HTTP/1.1" 302', stderr="")
        with mock.patch.object(runner, "compose", return_value=unsafe):
            with self.assertRaisesRegex(RuntimeError, "request query string"):
                runner.verify_auth_edge_logs_do_not_contain_query_strings({}, "subpilot-disposable")
        safe = mock.Mock(returncode=0, stdout='client [time] "GET /auth/callback HTTP/1.1" 200', stderr="")
        with mock.patch.object(runner, "compose", return_value=safe):
            runner.verify_auth_edge_logs_do_not_contain_query_strings({}, "subpilot-disposable")

    def test_media_log_scan_catches_dynamic_device_credentials_and_browser_values(self):
        with tempfile.TemporaryDirectory(prefix="subpilot-media-logscan-") as tmp:
            runtime = Path(tmp)
            runtime.chmod(0o700)
            env_path, _ = runner.make_environment(runtime, "subpilot-20261023-a1b2c3d4", "172.31.240.0/24",
                                                  {"api": 22001, "ui": 22002, "auth": 22003, "webrtc": 22004, "ice": 22005, "mtx": 22006},
                                                  "dGVzdC1zcGtp")
            values = runner.read_environment_file(env_path)
            device_credential = "synthetic-dynamic-device-credential"
            media_grant = "synthetic-dynamic-media-grant"
            Path(values["SIM01_DEVICE_CREDENTIALS_FILE"]).write_text(json.dumps({"TM-CAM-0005": device_credential}))
            Path(values["SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"]).write_text(json.dumps([media_grant]))
            with mock.patch.object(runner, "compose", return_value=mock.Mock(returncode=0, stdout=f"service log {device_credential} {media_grant}", stderr="")):
                with self.assertRaisesRegex(RuntimeError, "generated credential values") as raised:
                    runner.verify_media_logs_do_not_contain_credentials(env_path, "subpilot-20261023-a1b2c3d4")
            self.assertNotIn(device_credential, str(raised.exception))
            self.assertNotIn(media_grant, str(raised.exception))

    def test_ownership_postgres_tests_receive_private_database_and_migrations(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml").read_text()
        section = compose.split("  acceptance-go-tests:\n", 1)[1].split("\n  camera-platform:\n", 1)[0]
        self.assertIn("CAMERA_OWNERSHIP_TEST_DATABASE_URL:", section)
        self.assertIn("CAMERA_OWNERSHIP_TEST_MIGRATIONS_DIR: /src/migrations", section)

    def test_odm_browser_receives_independently_generated_run_identity(self):
        compose = (ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml").read_text()
        section = compose.split("  acceptance-browser:\n", 1)[1].split("\n  acceptance-provisioner:\n", 1)[0]
        self.assertIn("SIM01_RUN_ID: ${SIM01_RUN_ID:?independent acceptance run identity required}", section)

    def test_media_inventory_rejects_duplicate_configured_path_identity(self):
        with self.assertRaisesRegex(RuntimeError, "inventory is invalid"):
            self._media_inventory_call([], "TM-CAM-9001=odm-agent-9001,TM-CAM-9002=odm-agent-9001")

    def test_media_inventory_rejects_duplicate_api_path_records(self):
        inactive = {"name": "odm-agent-9001", "ready": False, "readers": [], "source": None}
        active = {"name": "odm-agent-9001", "ready": True, "readers": [], "source": {"type": "publisher"}}
        for records in ([active, inactive], [inactive, active]):
            with self.subTest(order=[item["ready"] for item in records]):
                with self.assertRaisesRegex(RuntimeError, "duplicate path"):
                    self._media_inventory_call(records)

    def test_media_inventory_rejects_malformed_expected_path_record(self):
        with self.assertRaisesRegex(RuntimeError, "reader inventory is malformed"):
            self._media_inventory_call([{"name": "odm-agent-9001", "ready": False, "readers": None}])

    def test_media_inventory_rejects_missing_null_and_string_readiness(self):
        invalid_records = [
            {"name": "odm-agent-9001", "readers": [], "source": {"type": "publisher"}},
            {"name": "odm-agent-9001", "ready": None, "readers": [], "source": {"type": "publisher"}},
            {"name": "odm-agent-9001", "ready": "true", "readers": [], "source": {"type": "publisher"}},
        ]
        for item in invalid_records:
            with self.subTest(readiness=item.get("ready", "missing")):
                with self.assertRaisesRegex(RuntimeError, "readiness observation is malformed"):
                    self._media_inventory_call([item])

    def test_media_inventory_does_not_hide_unready_publisher(self):
        item = {"name": "odm-agent-9001", "ready": False, "readers": [],
                "source": {"type": "publisher"}}
        result = self._media_inventory_call([item])
        self.assertIs(result["paths"]["odm-agent-9001"]["ready"], False)
        self.assertIs(result["paths"]["odm-agent-9001"]["publisher"], True)


if __name__ == "__main__":
    unittest.main()
